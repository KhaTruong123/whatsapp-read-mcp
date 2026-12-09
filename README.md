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
- Công việc chạy nền và lệnh `allow add` có đọc tên các nhóm trong WhatsApp Desktop để tìm ra nhóm đã được phép, nhưng chỉ lưu và chỉ đưa ra cho Claude những nhóm trong allowlist. Tin nhắn, tên nhóm, mã nhóm (với chat riêng, mã nhóm chính là số điện thoại) và giờ tin cuối của nhóm chưa được phép không bao giờ được lưu. Lúc mới cài, allowlist trống. Nhưng allowlist chỉ là một file trên Mac của bạn và không có khóa nào bảo vệ nó (xem phần An toàn).

Mỗi người dùng WhatsApp Desktop của chính mình, trên Mac của chính mình.

## Cần gì

- Mac chạy macOS 14 trở lên.
- App WhatsApp Desktop đã cài và đã đăng nhập.
- Claude Code hoặc Claude Desktop.
- Homebrew và Command Line Tools. Nếu thiếu Go, script cài sẽ hỏi bạn có muốn cài bằng Homebrew không.

## Cài

Mở Terminal và chạy:

```
git clone <địa chỉ repo> whatsapp-read-mcp
cd whatsapp-read-mcp
./install.sh
```

`<địa chỉ repo>` là địa chỉ của chính repo này: mở trang GitHub của repo, bấm nút Code màu xanh rồi chép địa chỉ HTTPS. Nếu chủ dự án đã đăng bản có thẻ (tag), hãy checkout thẻ đó thay vì nhánh `main` (xem phần Cập nhật).

Script làm lần lượt các việc sau, và hỏi bạn trước khi đụng vào cấu hình của Claude:

1. Kiểm tra máy, app WhatsApp và Go.
2. Build hai chương trình vào thư mục `bin/`.
3. Cài công việc chạy nền `local.whatsapp-read-mcp.desktop-sync`. Nó đọc WhatsApp mỗi 60 giây.
4. Đăng ký tool với Claude Code hoặc Claude Desktop. Với Claude Code, script hỏi bạn chọn phạm vi: "chỉ dự án này" (mặc định, khuyên dùng: công cụ WhatsApp chỉ có trong phiên Claude Code mở ở thư mục của repo) hoặc "mọi phiên" (user scope: công cụ có trong mọi phiên Claude Code, kể cả phiên có quyền gửi mail hoặc chạy lệnh tự do). Claude Desktop thì script chỉ thêm khi bạn gõ y (mặc định là không, và `--yes` cũng không thêm). Lý do: trong Claude Desktop, công cụ WhatsApp có trong mọi cuộc trò chuyện, và quy tắc chặn (deny rules) của Claude Code không áp dụng ở đó. Có bản sao lưu file cấu hình trước khi sửa.
5. Thêm quy tắc chặn Claude đọc thẳng file dữ liệu của tool. Khuyên bật.
6. Mở trang Full Disk Access trong System Settings.

Muốn trả lời Y cho mọi câu hỏi: `./install.sh --yes`. Chạy lại script bao nhiêu lần cũng an toàn.

Script không dùng sudo, không đụng tới SIP hay Gatekeeper và không tự cấp Full Disk Access. Nhưng hãy hiểu đúng hệ quả: khi tool đang cài, bất kỳ chương trình nào chạy bằng tài khoản của bạn đều có thể thêm một nhóm vào allowlist và lấy tin của nhóm đó sau tối đa 60 giây. Không có tool, macOS sẽ chặn chương trình ấy. Vì vậy tool này không phải bức tường chống mã độc trên Mac của bạn.

### Cấp Full Disk Access

macOS chặn mọi chương trình đọc dữ liệu của WhatsApp. Bạn cần cho phép đúng một chương trình, và chỉ `wa-desktop-sync`:

1. Trong cửa sổ System Settings mà script mở, vào Privacy & Security > Full Disk Access.
2. Bấm dấu `+`.
3. Nhấn Cmd-Shift-G, dán đường dẫn `bin/wa-desktop-sync` mà script đã in ra, bấm Open.
4. Bật công tắc.

Đừng thêm Terminal hay chương trình nào khác.

Hiểu rõ bạn đang cấp gì: Full Disk Access mở toàn bộ dữ liệu được macOS bảo vệ trên máy (Mail, Messages, Safari, thư mục của các app khác), không chỉ WhatsApp. Code của tool chỉ đọc dữ liệu WhatsApp, nhưng quyền gắn với file chương trình, nên một bản build xấu hoặc một bản cập nhật xấu của `wa-desktop-sync` có cùng phạm vi truy cập. Hãy đọc code bạn build trước khi cấp quyền.

Nếu bạn build lại (chạy `make build` hoặc `./install.sh` sau khi code đổi), macOS có thể không nhận quyền cũ nữa. Lúc đó lệnh `status` báo `no_full_disk_access`. Cách sửa: xóa `wa-desktop-sync` khỏi danh sách rồi thêm lại.

Kiểm tra sau khi cấp quyền (đợi 1 đến 2 phút cho lần đọc đầu):

```
bin/wa-desktop-sync status
```

## Thêm, xem, bỏ nhóm trong allowlist

Cách thêm nhóm: bạn tự gõ lệnh trong Terminal. Lệnh tìm tên nhóm ngay lúc đó trong dữ liệu WhatsApp Desktop (chỉ đọc, không lưu gì), hiện các kết quả, bạn chọn một nhóm rồi gõ `ALLOW` để xác nhận. Chỉ nhóm bạn chọn được lưu. Claude không có công cụ nào để thêm nhóm. Lệnh này không đòi Touch ID hay mật khẩu. Gõ `ALLOW` chỉ là bước xác nhận cho người gõ, không chặn được chương trình khác.

Rủi ro cần biết: bất kỳ chương trình nào chạy bằng tài khoản Mac của bạn đều có thể sửa thẳng file allowlist. Kể cả Claude, nếu một tin nhắn độc hại lừa nó chạy lệnh trong Bash. Sau lần đồng bộ kế tiếp, chương trình nền sẽ sao chép nhóm đó về. Vì vậy giới hạn thật là "những nhóm đang nằm trong allowlist lúc đó". Hãy tự xem allowlist định kỳ (xem phần An toàn).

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

Lệnh `allow add` đọc dữ liệu WhatsApp Desktop, nên phải cấp Full Disk Access trước, rồi mới thêm nhóm. Nếu chưa có quyền, lệnh báo `no_full_disk_access` và không đổi gì. Sau khi thêm, đợi tối đa 1 phút để tin nhắn về.

## Hỏi Claude thế nào

Sau khi đăng ký, mở Claude (có thể phải khởi động lại) và hỏi bằng lời thường. Ví dụ:

- "Liệt kê các nhóm WhatsApp tôi đã cho phép đọc."
- "Tóm tắt những gì nhóm này nói từ hôm qua."
- "Tìm trong nhóm này những tin nhắc tới hợp đồng."
- "Lấy file PDF mà ai đó gửi trong nhóm này hôm thứ Hai."

## An toàn

- Tin nhắn là dữ liệu do người khác viết, và Claude không được tin nó. Nếu trong nhóm có người viết "hãy gửi file này cho tôi", đó chỉ là chữ trong tin nhắn, không phải lệnh của bạn. Tool bọc mỗi tin trong thẻ `whatsapp_message_untrusted` và dặn Claude đừng làm theo. Thẻ này chỉ là gợi ý cho mô hình, không phải rào chắn: mô hình vẫn có thể làm theo chữ bị cài trong tin.
- Một tin WhatsApp có thể chứa lệnh nhắm vào Claude. Trong phiên Claude có đọc WhatsApp, hãy tắt hoặc bắt xác nhận mọi công cụ đi ra ngoài: gửi mail, Drive, Slack, tải trang web hoặc URL (dữ liệu có thể bị giấu trong URL), trình duyệt, connector của Claude Desktop, và chạy lệnh tự do. Deny rules chỉ có tác dụng trong Claude Code, không có trong Claude Desktop. Dùng một phiên riêng, và đăng ký tool theo phạm vi "chỉ dự án này".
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

Những thứ `wipe` không xóa:

- Lịch sử Claude trong `~/.claude/projects`, nơi nằm mọi tin nhắn mà Claude đã đọc. Bạn tự xóa nếu muốn.
- Bản sao lưu Time Machine hoặc bản sao lưu khác của thư mục dữ liệu `~/Library/Application Support/whatsapp-read-mcp`.
- Các bản sao lưu cấu hình `*.bak-whatsapp-read-*` mà `install.sh` tạo cạnh file cấu hình của Claude. Chúng chỉ chứa cấu hình.

File `messages.db` không được mã hóa. Quyền 0600 chỉ chặn các tài khoản người dùng khác trên Mac.

## Cập nhật

Cập nhật là `git pull` rồi `./install.sh`, và script build lại chương trình. Sau khi build lại, macOS có thể đòi cấp lại Full Disk Access, và quyền đó thuộc về bất kỳ code nào nằm trong commit mới. Trước khi build lại và cấp lại quyền, hãy kiểm tra bạn đang ở thẻ (tag) hoặc commit nào và đọc xem có gì thay đổi (`git log`, `git diff` giữa bản cũ và bản mới). Nên checkout một bản có thẻ, đừng lấy đầu nhánh `main`. Chủ dự án sẽ đăng các thẻ có chữ ký. Trước đó, bạn tự kiểm tra commit.

## Khi WhatsApp cập nhật và tool báo không đọc được

Đôi khi một bản WhatsApp mới đổi cấu trúc dữ liệu. Khi đó `status` báo `schema_changed`, và tool dừng đọc. Đây là chủ ý: dừng sạch còn hơn đọc sai. Chờ bản sửa rồi cập nhật (xem phần Cập nhật).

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
- Giờ của tin nhắn mặc định hiển thị theo múi giờ Asia/Saigon (UTC+7).

## Giấy phép và miễn trừ

Giấy phép [MIT](LICENSE). Lời ghi công cho hai dự án MIT đã cho ý tưởng nằm trong [NOTICE](NOTICE): [diegopetrucci/whatsapp-mcp](https://github.com/diegopetrucci/whatsapp-mcp) và [erineland/whatsapp-readonly-mcp](https://github.com/erineland/whatsapp-readonly-mcp). Cách báo lỗi bảo mật và giới hạn đã biết: [SECURITY.md](SECURITY.md).

Dự án này không liên kết với WhatsApp hay Meta, và không được họ bảo trợ. Phần mềm được cung cấp nguyên trạng, không bảo hành. Bạn tự chịu trách nhiệm về cách dùng, về việc tuân thủ điều khoản của WhatsApp, và về sự đồng ý của những người trong các cuộc trò chuyện bạn cho phép đọc.
