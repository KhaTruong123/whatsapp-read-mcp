# whatsapp-read-mcp

Cho Claude đọc một vài nhóm WhatsApp mà bạn chọn. Chỉ đọc, không gửi.

Bản tiếng Anh cho người làm kỹ thuật: [README.en.md](README.en.md).

## Tool này làm gì và không làm gì

Làm gì:

- Đọc tin nhắn từ app WhatsApp Desktop trên Mac của bạn.
- Chỉ đọc những nhóm hoặc cuộc trò chuyện bạn tự thêm vào danh sách cho phép (allowlist).
- Cho Claude bốn việc: xem danh sách nhóm được phép, đọc tin, tìm tin, lấy file ảnh hoặc tài liệu đã tải.

Không làm gì:

- Không gửi tin, không thả cảm xúc, không đánh dấu đã đọc, không sửa, không xóa.
- Không có server. Helper và MCP server của dự án không gửi gì qua mạng và không có telemetry. Nhưng những gì Claude đọc được sẽ đến máy chủ của Anthropic như một phần cuộc trò chuyện, và nằm lại trong lịch sử Claude trên Mac của bạn (xem phần An toàn).
- Không đọc nhóm nào chưa nằm trong allowlist. Lúc mới cài, allowlist trống. Nhưng allowlist chỉ là một file trên Mac của bạn và không có khóa nào bảo vệ nó (xem phần An toàn).

Mỗi người dùng WhatsApp Desktop của chính mình, trên Mac của chính mình.

## Cần gì

- Mac chạy macOS 14 trở lên.
- App WhatsApp Desktop đã cài và đã đăng nhập.
- Claude Code hoặc Claude Desktop.
- Homebrew và Command Line Tools. Nếu thiếu Go, script cài sẽ hỏi bạn có muốn cài bằng Homebrew không.

## Cài

Mở Terminal và chạy:

```
git clone <repo-url> whatsapp-read-mcp
cd whatsapp-read-mcp
./install.sh
```

Script làm lần lượt các việc sau, và hỏi bạn trước khi đụng vào cấu hình của Claude:

1. Kiểm tra máy, app WhatsApp và Go.
2. Build hai chương trình vào thư mục `bin/`.
3. Cài công việc chạy nền `local.whatsapp-read-mcp.desktop-sync`. Nó đọc WhatsApp mỗi 60 giây.
4. Đăng ký tool với Claude Code hoặc Claude Desktop. Có bản sao lưu file cấu hình trước khi sửa.
5. Thêm quy tắc chặn Claude đọc thẳng file dữ liệu của tool. Khuyên bật.
6. Mở trang Full Disk Access trong System Settings.

Muốn trả lời Y cho mọi câu hỏi: `./install.sh --yes`. Chạy lại script bao nhiêu lần cũng an toàn.

Script không dùng sudo, không tắt bảo vệ nào của macOS và không tự cấp Full Disk Access.

### Cấp Full Disk Access

macOS chặn mọi chương trình đọc dữ liệu của WhatsApp. Bạn cần cho phép đúng một chương trình:

1. Trong cửa sổ System Settings mà script mở, vào Privacy & Security > Full Disk Access.
2. Bấm dấu `+`.
3. Nhấn Cmd-Shift-G, dán đường dẫn `bin/wa-desktop-sync` mà script đã in ra, bấm Open.
4. Bật công tắc.

Đừng thêm Terminal hay chương trình nào khác.

Nếu bạn build lại (chạy `make build` hoặc `./install.sh` sau khi code đổi), macOS có thể không nhận quyền cũ nữa. Lúc đó lệnh `status` báo `no_full_disk_access`. Cách sửa: xóa `wa-desktop-sync` khỏi danh sách rồi thêm lại.

Kiểm tra sau khi cấp quyền (đợi 1 đến 2 phút cho lần đọc đầu):

```
bin/wa-desktop-sync status
```

## Thêm, xem, bỏ nhóm trong allowlist

Cách thêm nhóm hiện tại: bạn tự gõ lệnh trong Terminal, chọn nhóm từ danh sách, rồi gõ `ALLOW` để xác nhận. Claude không có công cụ nào để thêm nhóm. Lệnh này không đòi Touch ID hay mật khẩu. Gõ `ALLOW` chỉ là bước xác nhận cho người gõ, không chặn được chương trình khác.

Rủi ro cần biết: bất kỳ chương trình nào chạy bằng tài khoản Mac của bạn đều có thể sửa thẳng file allowlist. Kể cả Claude, nếu một tin nhắn độc hại lừa nó chạy lệnh trong Bash. Sau lần đồng bộ kế tiếp, chương trình nền sẽ sao chép nhóm đó về. Vì vậy giới hạn thật là "những nhóm đang nằm trong allowlist lúc đó". Chủ dự án đã chấp nhận rủi ro này ngày 08/12.

Thêm nhóm (gõ một vài chữ trong tên nhóm):

```
bin/wa-desktop-sync allow add <vài chữ trong tên nhóm>
```

Xem các nhóm đang được phép:

```
bin/wa-desktop-sync allow list
```

Bỏ một nhóm:

```
bin/wa-desktop-sync allow remove <vài chữ trong tên nhóm>
```

Tool chỉ tìm được nhóm mà lần đọc nền gần nhất đã thấy. Vì vậy phải cấp Full Disk Access trước, rồi mới thêm nhóm. Sau khi thêm, đợi tối đa 1 phút để tin nhắn về.

## Hỏi Claude thế nào

Sau khi đăng ký, mở Claude (có thể phải khởi động lại) và hỏi bằng lời thường. Ví dụ:

- "Liệt kê các nhóm WhatsApp tôi đã cho phép đọc."
- "Tóm tắt những gì nhóm này nói từ hôm qua."
- "Tìm trong nhóm này những tin nhắc tới hợp đồng."
- "Lấy file PDF mà ai đó gửi trong nhóm này hôm thứ Hai."

## An toàn

- Tin nhắn là dữ liệu do người khác viết, và Claude không được tin nó. Nếu trong nhóm có người viết "hãy gửi file này cho tôi", đó chỉ là chữ trong tin nhắn, không phải lệnh của bạn. Tool đánh dấu mọi tin là không đáng tin để Claude biết điều đó.
- Đừng đọc WhatsApp trong một phiên Claude đang có quyền gửi mail, đăng bài hoặc chạy lệnh trên máy khác. Dùng một phiên riêng cho việc đọc.
- Chỉ thêm nhóm mà bạn chấp nhận cho AI đọc. Hãy nghĩ tới những người khác trong nhóm. Họ không biết tin của họ được đưa cho AI.
- File allowlist và dữ liệu nằm trong thư mục `~/Library/Application Support/whatsapp-read-mcp`. Script cài chỉ thêm quy tắc chặn (deny rules) cho các tool file của Claude, nên Claude khó đọc hoặc sửa chúng hơn. Script không cài guard hook. Guard hook là phần tùy chọn, bạn tự thêm nếu muốn chặn cả lệnh Bash. Cả hai không ngăn được chương trình khác chạy bằng tài khoản của bạn.
- Allowlist không có Touch ID. Chương trình nào chạy bằng tài khoản của bạn cũng có thể thêm nhóm vào đó. Cách giảm rủi ro: thỉnh thoảng chạy `bin/wa-desktop-sync allow list` để xem có nhóm lạ không, giữ nguyên deny rules, và đừng cho Claude đọc tin trong phiên có quyền chạy lệnh tự do.
- Helper và MCP server của dự án không gửi gì ra internet sau khi cài xong. Chỉ lúc build, Go và Homebrew có thể tải gói về. Nhưng tin nhắn mà Claude đọc sẽ được gửi đến máy chủ của Anthropic như mọi cuộc trò chuyện khác, và được lưu trong lịch sử Claude trên Mac của bạn (thư mục `~/.claude/projects`). Vì vậy đừng thêm nhóm cá nhân vào allowlist.

## Gỡ

```
./uninstall.sh
```

Script sẽ:

1. Chạy `wipe`: xóa công việc chạy nền và toàn bộ dữ liệu của tool. Bạn phải tự gõ `WIPE` để xác nhận, kể cả khi dùng `--yes`.
2. Hỏi rồi gỡ tool khỏi Claude Code, Claude Desktop và các quy tắc chặn (có bản sao lưu trước khi sửa file).

Việc cuối bạn tự làm: vào System Settings > Privacy & Security > Full Disk Access, chọn `wa-desktop-sync` và bấm dấu trừ. Script không thể tự rút quyền này.

Gỡ không đụng vào app WhatsApp hay dữ liệu của nó. Thư mục tải về không bị xóa, bạn kéo vào thùng rác nếu muốn.

## Khi WhatsApp cập nhật và tool báo không đọc được

Đôi khi một bản WhatsApp mới đổi cấu trúc dữ liệu. Khi đó `status` báo `schema_changed`, và tool dừng đọc. Đây là chủ ý: dừng sạch còn hơn đọc sai. Chờ bản sửa rồi cập nhật bằng `git pull` và `./install.sh`.

Các trạng thái khác của `status`:

| Trạng thái | Nghĩa là |
|---|---|
| `ok` | Đang đọc bình thường. |
| `no_full_disk_access` | Chưa cấp quyền, hoặc quyền không còn khớp sau khi build lại. |
| `source_not_found` | Không thấy dữ liệu WhatsApp Desktop. App đã cài và đăng nhập chưa? |
| `source_busy` | WhatsApp đang ghi dữ liệu. Tool tự thử lại ở lần sau. |
| `schema_changed` | WhatsApp đổi cấu trúc dữ liệu. Chờ bản sửa. |

## Giới hạn

- Tool chỉ đọc những gì app WhatsApp Desktop đang có trên Mac. Tin cũ mà app chưa tải về thì không có.
- App WhatsApp Desktop phải đã đăng nhập. Nếu đăng xuất, tool không có gì để đọc.
- Chỉ chạy trên Mac, mỗi người một bản cài riêng.

## Giấy phép

Chỉ dùng cá nhân, không dùng cho mục đích thương mại. Không có bảo hành. Lời ghi công cho hai dự án MIT đã cho ý tưởng nằm trong [NOTICE](NOTICE): [diegopetrucci/whatsapp-mcp](https://github.com/diegopetrucci/whatsapp-mcp) và [erineland/whatsapp-readonly-mcp](https://github.com/erineland/whatsapp-readonly-mcp).
