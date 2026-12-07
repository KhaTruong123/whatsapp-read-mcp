// Command wa-mcp is the read-only WhatsApp MCP server. It speaks MCP over
// stdin and stdout; diagnostics go to stderr and never include message text.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/datadir"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/logx"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/mcpserver"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func main() { os.Exit(run()) }

func run() int {
	dir, err := datadir.Default()
	if err != nil {
		fmt.Fprintln(os.Stderr, "wa-mcp: cannot find the data directory")
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv := mcpserver.New(dir, logx.New(os.Stderr))
	defer func() { _ = srv.Close() }()
	if err := srv.Run(ctx, &mcp.StdioTransport{}); err != nil && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, "wa-mcp: server stopped with an error")
		return 1
	}
	return 0
}
