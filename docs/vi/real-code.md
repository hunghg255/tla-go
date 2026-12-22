# Kiểm code thật

Ba package Go đã phát hành, được kiểm bằng tla-go. Mỗi model copy code của thư viện
và thêm một phần khung: các input cần thử và những cam kết trong chính tài liệu của
thư viện, viết thành quy tắc. Các model nằm ở `testdata/models/real_*.go` và chạy
cùng mỗi lần `go test`.

| Code | Model | Input | Quy tắc | Kết luận |
| --- | --- | --- | --- | --- |
| `path.Clean`, `Split`, `Dir`, `Base` (thư viện chuẩn Go 1.26) | [real_path_clean.go](../../testdata/models/real_path_clean.go) | mọi path dài tới 4 ký tự từ `a`, `/`, `.` (121 path) | luỹ đẳng; không có dấu gạch chéo cuối trừ `/`; không có `//`, `/./`, `./` ở đầu hay `/.` ở cuối; path gốc vẫn là path gốc; `dir+file == path`; `Dir` không có dấu gạch chéo cuối; `Base` không bao giờ rỗng | qua |
| `golang.org/x/mod/semver` v0.44.0 | [real_semver.go](../../testdata/models/real_semver.go) | mọi bộ ba của 14 version, hợp lệ và không (2744 bộ ba) | `Compare` phản xứng và bắc cầu; chỉ bằng nhau khi cùng `Canonical`; `Max` là cận trên; `Canonical` hợp lệ, luỹ đẳng, giữ prerelease và bỏ build; `Sort` (`slices.SortFunc` với phép so sánh của chính package) sắp đúng bộ ba | qua |
| `github.com/sony/gobreaker` v1.0.0, máy trạng thái của `CircuitBreaker` | [real_gobreaker.go](../../testdata/models/real_gobreaker.go) | tối đa 4 request đồng thời, mỗi cái thành công hay thất bại, trong khi đồng hồ chạy mỗi lần 1s, tối đa 3 lần | tối đa `MaxRequests` request ở half-open; không gì lọt qua khi open; số đếm của một generation cộng lại đúng; expiry khớp với trạng thái; mutex rảnh giữa các lời gọi; `OnStateChange` chỉ nghe các thay đổi được phép | qua (945 trạng thái) |

Không tìm thấy bug nào trong code này. Đó là kết quả bình thường với code được dùng
rộng rãi như vậy. Để cho thấy các quy tắc có thể thất bại, mỗi model còn được kiểm
với một bug cố ý (một mutant):

| Mutant | Bị bắt bởi | Phản ví dụ |
| --- | --- | --- |
| `path.Clean`: `out.w > dotdot` thành `>=` | crash | `Run([".", "."])`: slice vượt phạm vi trong `lazybuf.string`, ở đúng dòng đó trên code đã biên dịch |
| `semver`: định danh prerelease dạng số luôn đứng trước | `Antisymmetric` | `Compare("v1.0.0-a", "v1.0.0-0")` và chiều ngược lại đều là -1 |
| `gobreaker`: `afterRequest` bỏ phần kiểm generation | `CountsAddUp` ([real_gobreaker_mutant.go](../../testdata/models/real_gobreaker_mutant.go)) | một request bắt đầu, chu kỳ closed hết hạn, rồi lỗi của nó rơi vào số đếm của generation mới |
| `gobreaker`: half-open không còn từ chối khi vượt `MaxRequests` | `HalfOpenLimited` (với 6 request, `--max-tasks 3`) | hai lỗi làm breaker ngắt, timeout trôi qua, ba request lọt qua |

Mọi phản ví dụ đều được chạy lại trên code đã biên dịch và tới cùng các trạng thái.

## Code được đưa vào thế nào

- **Hàm thuần** (`path`, `semver`): code được copy không đổi. Ngoại lệ duy nhất là
  một hàm nội bộ (`bytealg.LastIndexByteString`), viết lại thành vòng lặp. Input là
  các biến trạng thái `//tla:any`, nên mỗi input là một trạng thái đầu và mọi quy
  tắc được kiểm trên nó. Một kiểu string có tên với các hằng (`type Ver string`)
  chọn ra các giá trị đáng chú ý.
- **Máy trạng thái có khoá** (`gobreaker`): cả file được copy nguyên văn, gồm cả
  `time.Now()` và `time.Time`: chúng chạy trên [đồng hồ logic](time.md) của tla-go,
  được bộ kiểm cho chạy ở giữa mọi cặp bước, và replay chạy code đã biên dịch trên
  cùng đồng hồ. Các hàm trong settings (`readyToTrip`, `isSuccessful`,
  `onStateChange`) vẫn là trường kiểu hàm; phần khung điền closure vào, như người
  dùng thật sẽ làm. `Execute` thành `Request`: `beforeRequest`, rồi `tla.Yield()`
  thay cho chính request, rồi `afterRequest`. Các request khác và đồng hồ chạy
  trong lúc dừng đó.

## Bài học rút ra

- **Kiểm hàm thuần bằng input `//tla:any`, không bằng action.** Action
  `Run(input []Tok)` có thể chạy lại từ mọi trạng thái, nên N input tạo ra N² bước
  chuyển. Với 19608 input thì mất hàng giờ. Dưới dạng trạng thái đầu, cũng 19608
  input đó chỉ mất một giây.
- **Đồng hồ có giới hạn sẽ deadlock.** Với `--max-clock-steps`, một breaker đang
  open mà timeout nằm sau bước cuối thì không còn bước nào. `--check-deadlock` báo
  điều đó, nhưng đấy là giới hạn của phần khung, không phải bug. Chỉ kiểm deadlock
  khi mọi trạng thái đều phải có lối ra.
- **Nó đã thêm gì cho tla-go.** Lần chạy đầu cần giá trị hàm
  (`slices.SortFunc(list, compareVersion)` trong semver, các callback trong settings
  của gobreaker). Giờ chúng chạy được trong engine gốc: closure bắt biến theo tham
  chiếu, và các hàm sort nhận hàm so sánh dùng chính sort của Go. Lần chạy đó cũng
  thêm các hàm `strings` mà code cần: `Cut`, `LastIndex`, `IndexByte`,
  `LastIndexByte`, `Compare`, `ContainsRune` và `ContainsAny`.
- **Rồi đến thời gian logic.** Model gobreaker đầu tiên viết lại `time.Time` bằng tay
  thành một bộ đếm nhịp. Với đồng hồ logic, thư viện chạy nguyên như đã viết: vẫn 945
  trạng thái, và vẫn bắt được hai mutant đó.
