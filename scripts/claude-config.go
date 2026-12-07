//go:build ignore

// Command claude-config edits the JSON settings files of Claude Code and Claude
// Desktop for install.sh and uninstall.sh. It keeps every key it does not know,
// refuses to touch a file that is not valid JSON, and copies the old file to a
// timestamped backup before it changes anything. It prints "changed" or
// "unchanged". Key order in a changed file is alphabetical.
//
//	claude-config deny-add FILE RULE...
//	claude-config deny-remove FILE RULE...
//	claude-config server-add FILE NAME COMMAND
//	claude-config server-remove FILE NAME
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"time"
)

func main() {
	changed, err := run(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "claude-config:", err)
		os.Exit(1)
	}
	if changed {
		fmt.Println("changed")
	} else {
		fmt.Println("unchanged")
	}
}

func run(args []string) (bool, error) {
	if len(args) < 2 {
		return false, errors.New("usage: claude-config COMMAND FILE ARGS...")
	}
	cmd, file, rest := args[0], args[1], args[2:]
	doc, mode, existed, err := load(file)
	if err != nil {
		return false, err
	}
	before, _ := json.Marshal(doc)
	switch {
	case cmd == "deny-add" && len(rest) > 0:
		err = editDeny(doc, rest, true)
	case cmd == "deny-remove" && len(rest) > 0:
		err = editDeny(doc, rest, false)
	case cmd == "server-add" && len(rest) == 2:
		err = editServer(doc, rest[0], rest[1])
	case cmd == "server-remove" && len(rest) == 1:
		err = editServer(doc, rest[0], "")
	default:
		return false, errors.New("unknown command or wrong number of arguments")
	}
	if err != nil {
		return false, err
	}
	after, _ := json.Marshal(doc)
	if string(before) == string(after) {
		return false, nil
	}
	if existed {
		if err := backup(file, mode); err != nil {
			return false, err
		}
	}
	return true, save(file, doc, mode)
}

func load(file string) (map[string]any, fs.FileMode, bool, error) {
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]any{}, 0o600, false, nil
	}
	if err != nil {
		return nil, 0, false, err
	}
	info, err := os.Stat(file)
	if err != nil {
		return nil, 0, false, err
	}
	doc := map[string]any{}
	if len(data) > 0 {
		if err := json.Unmarshal(data, &doc); err != nil {
			return nil, 0, false, fmt.Errorf("%s is not valid JSON, left unchanged", file)
		}
	}
	return doc, info.Mode().Perm(), true, nil
}

func backup(file string, mode fs.FileMode) error {
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	name := file + ".bak-whatsapp-read-" + time.Now().Format("20060102-150405")
	return os.WriteFile(name, data, mode)
}

// save writes to a temporary file in the same folder and renames it, so a
// crash never leaves a half-written settings file.
func save(file string, doc map[string]any, mode fs.FileMode) error {
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), ".claude-config-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(out, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), file)
}

func object(parent map[string]any, key string) (map[string]any, error) {
	v, ok := parent[key]
	if !ok {
		m := map[string]any{}
		parent[key] = m
		return m, nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%q is not an object, left unchanged", key)
	}
	return m, nil
}

func editDeny(doc map[string]any, rules []string, add bool) error {
	perms, err := object(doc, "permissions")
	if err != nil {
		return err
	}
	var list []any
	if v, ok := perms["deny"]; ok {
		if list, ok = v.([]any); !ok {
			return errors.New(`"permissions.deny" is not a list, left unchanged`)
		}
	}
	for _, rule := range rules {
		idx := -1
		for i, item := range list {
			if reflect.DeepEqual(item, rule) {
				idx = i
				break
			}
		}
		switch {
		case add && idx < 0:
			list = append(list, rule)
		case !add && idx >= 0:
			list = append(list[:idx], list[idx+1:]...)
		}
	}
	if len(list) == 0 && !add {
		delete(perms, "deny")
		if len(perms) == 0 {
			delete(doc, "permissions")
		}
		return nil
	}
	perms["deny"] = list
	return nil
}

// editServer sets mcpServers[name] when command is not empty and removes it otherwise.
func editServer(doc map[string]any, name, command string) error {
	servers, err := object(doc, "mcpServers")
	if err != nil {
		return err
	}
	if command == "" {
		delete(servers, name)
		if len(servers) == 0 {
			delete(doc, "mcpServers")
		}
		return nil
	}
	servers[name] = map[string]any{"command": command}
	return nil
}
