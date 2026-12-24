# So sánh với tla-py và tla-ts

[tla-py](https://github.com/theexperiencecompany/tla-py) làm cho Python, và
[tla-ts](https://github.com/aidenybai/tla-ts) làm cho TypeScript, điều mà tla-go làm
cho Go. Trang này liệt kê những gì đã có. Mục được tick là đã xong; mục chưa tick là
lộ trình, mục giá trị nhất đứng đầu mỗi phần.

## Kiểm code

- [x] Đọc trạng thái, action và quy tắc từ code thường; return sớm nghĩa là action
      không được phép (không phải một bước)
- [x] Giá trị theo kiểu: bool, int nhỏ, float, string, hằng có tên (enum của Go),
      struct, mảng, slice, map, con trỏ tới struct; `//tla:values` cho giá trị chính
      xác (`Literal` của tla-py)
- [x] Bắt đầu từ mọi giá trị của một biến (`//tla:any`, biến có kiểu mà không có giá
      trị của tla-py)
- [x] Lỗi runtime làm phép kiểm thất bại; `--strict-panics` / `--crashes` thất bại cả
      khi model tự panic; `//tla:expected` và `--expect` khai báo các panic có chủ
      đích (`@tla.expected`, `--expect` của tla-py)
- [x] `recover`, với các lời gọi `defer` khi panic và đúng nội dung lỗi của Go (tla-py
      chạy `try`/`except` của Python). Chỉ có ở engine gốc.
- [x] Kiểm deadlock (`--check-deadlock`)
- [x] Nói hàm nào được kiểm và vì sao hàm khác không (`--explain`)
- [x] Method, value và pointer receiver, aliasing qua con trỏ và map, `func init`
- [x] Đồng thời: `tla.Yield` (`await` của tla-py), `sync.Mutex`, `--max-tasks`,
      `//tla:max_calls` (`@tla.max_calls` của tla-py)
- [x] Mọi phản ví dụ được chạy lại trên code đã biên dịch (tla-py chạy lại trên
      Python thật)
- [x] `--replay SCHEDULE` và dòng `Replay it:` ở mọi vi phạm an toàn
- [ ] **Kiểm code ở package khác mà không đổi gì.** Model import package của bạn và
      gọi các hàm của nó, như tla-py import code ứng dụng và tla-ts kiểm các model
      `[name].tla.ts`. Hiện tại hàm phải được copy vào model. Kế hoạch: load module
      bằng `golang.org/x/tools/go/packages` và chạy các hàm import trong trình thông
      dịch, với biến package của chúng là trạng thái.
- [x] **Goroutine, channel, `select`** do tla-go lập lịch (tla-py chạy `create_task`,
      `gather`, `TaskGroup`, `Queue`, `Event` trên event loop nó điều khiển): lệnh
      `go` khởi động một task, thao tác channel không hoàn tất được sẽ chặn nó, như
      runtime của Go; mọi case `select` sẵn sàng đều được thử (`choosing` trong lịch
      chạy); `//tla:fair` trên hàm của goroutine. Chỉ có ở engine gốc; không replay.
      Xem [channels.md](channels.md).
- [x] `sync.WaitGroup` (`Add`, `Done`, `Wait`, `Go`), với panic của Go khi bộ đếm âm
      và khi dùng lại trước khi `Wait` return.
- [x] `sync.RWMutex` (`RLock`, `RUnlock`, `Lock`, `Unlock`, `TryLock`, `TryRLock`)
      với luật ưu tiên người ghi của Go; được chạy lại trên code đã biên dịch khi
      không lời gọi nào trong trace bị chặn.
- [x] `sync.Mutex`, `RWMutex` và `WaitGroup` nhúng, con trỏ tới chúng, và bản sao của
      chúng là các khoá riêng.
- [ ] `sync.Cond`, `context`.
- [ ] **Tiêm lỗi và vật thế thân** (`tla.environment`, `tla.bind`, `tla.state`,
      `tla.peek`, `--max-faults` của tla-py): mọi lời gọi trên một giá trị interface
      đã khai báo có thể dừng và lỗi trước hoặc sau khi chạy. Trong Go, làm qua
      interface là tự nhiên.
- [x] **Thời gian logic** (`tla.clock`, `--max-clock-steps` của tla-py): `time.Now`,
      `Since`, `Until`, `Sleep` và method của `Time` và `Duration` trên một đồng hồ
      trong trạng thái, chạy bằng các bước "time passes" (`--clock-step`,
      `--max-clock-steps`, `--fair-clock`); `tick` trong lịch chạy; replay chạy code
      đã biên dịch trên cùng đồng hồ. gobreaker giờ được kiểm nguyên văn. Chỉ có ở
      engine gốc. Xem [time.md](time.md).
- [x] Timer (`time.After`, `NewTimer`, `NewTicker`, `Tick`, `Stop`, `Reset`) với ngữ
      nghĩa của Go 1.23, trên đồng hồ logic.
- [ ] `time.AfterFunc`, `context.WithTimeout`. `rand` và `uuid` tất định (tla-py) cũng
      chưa có.
- [x] Giá trị hàm và closure (bắt biến theo tham chiếu, biến lặp riêng cho mỗi vòng),
      với `slices.SortFunc`, `sort.Slice` và các dạng stable chạy chính sort của Go.
      Chỉ có ở engine gốc.
- [x] Interface, type switch và type assertion, kiểu lỗi của riêng bạn với `errors.Is`
      và `errors.As`. Chỉ có ở engine gốc.
- [x] Generics: hàm và kiểu generic, trên cả hai engine.
- [ ] Check: hàm exported `func() error` làm quy tắc phải trả nil (loại check chỉ cần
      chạy được của tla-py).

## Tính chất

- [x] `//tla:always` với `tla.Old` (`@tla.always` của tla-py, `@always` của tla-ts)
- [x] `//tla:eventually`, `always_eventually`, `eventually_always`, `leads_to`
- [x] Fairness: `//tla:fair`, `//tla:strong_fair`, cho từng bộ tham số
- [x] Model không có action và quy tắc nào bị từ chối, và action chưa từng đổi trạng
      thái được nêu tên (như tla-py)
- [x] Constraint trạng thái, theo ngữ nghĩa của TLC (trạng thái bị cắt vẫn được kiểm
      nhưng không được giữ hay khám phá tiếp)

## TLC và spec TLA+

- [x] Dịch model sang TLA+ và kiểm bằng TLC (`--engine tlc`), đối chiếu kết luận, quy
      tắc, số trạng thái và độ dài trace với engine gốc; `--no-cross-check`
- [x] TLC ghim ở v1.8.0, được tải về và kiểm SHA-256, hoặc `TLA2TOOLS_JAR`
- [x] Kiểm một `Spec.tla` thuần với `Spec.cfg` của nó; tuỳ chọn của TLC được chuyển
      thẳng; nhiều file và glob trong một lần chạy
- [x] Tuỳ chọn của TLC trên model Go: chuyển tiếp, hoặc từ chối kèm lý do
- [x] `--frame`, `--emit-tla`
- [ ] Dịch thêm Go: float, con trỏ, `defer` tổng quát, `tla.Yield` trong vòng lặp và
      hàm phụ, error và các hàm `strings`/`fmt` (tla-py có sẵn runtime `PyLib.tla` cho
      những thứ này).
- [ ] Giữ output của TLC giữa các lần chạy, theo hash của module và tuỳ chọn
      (`TLA_PY_TLC_CACHE` của tla-py), và chạy đua một TLC song song
      (`TLA_PY_WORKERS`).
- [ ] `-simulate` trên model Go, trace vẫn được chạy lại.
- [ ] TLC làm engine mặc định. tla-go mặc định dùng `native` để lập trình viên Go
      không cần Java; tla-py mặc định dùng TLC.

## Chứng minh, API và công cụ

- [x] Go API: `tlago.Check`, `tlago.Run`, `tlago.TLA` (`compile`/`check` của tla-py,
      API của tla-ts)
- [x] Tài liệu cho người (`docs/`) và cho mô hình ngôn ngữ (`docs/llms.txt`), skill cho
      agent (`skills/tla-go`, `skills/finding-bugs`), prompt
      ([Coding agent](coding-agents.md))
- [x] Playground chạy bộ kiểm trong trình duyệt (WebAssembly), có trace, đồ thị trạng
      thái và bản dịch TLA+, như tla-ts. Replay cần trình biên dịch Go nên chỉ chạy
      trên máy của bạn.
- [x] Trang web và tài liệu bằng tiếng Anh và tiếng Việt (`docs/vi`).
- [x] Trình thông dịch được fuzz so với trình biên dịch Go.
- [x] CI: `go vet`, `gofmt`, test, và TLC khớp trên mọi model
- [ ] Chứng minh module TLA+ bằng TLAPM (`tla-go tlapm Module.tla`; tla-py và tla-ts
      đều có). Ít giá trị với người dùng Go; sẽ bọc một bản TLAPM ghim sẵn nếu có người
      cần.
- [ ] `parse_module`, `parse_config`, `format_value` trong API (cần một parser TLA+
      viết bằng Go, hoặc SANY qua Java).
- [ ] Một GitHub Action kiểm model của pull request ở base và head rồi comment những gì
      đã đổi (`action.yml` của tla-ts).
- [ ] Statechart của các trạng thái đã kiểm (skill `statechart.ts` của tla-ts):
      `--dump-graph` ra DOT hoặc Mermaid.
- [ ] Phát hành: version có tag, CHANGELOG, Docker image, LICENSE (do chủ dự án chọn),
      danh mục bug tìm được trong các package Go thật (`bugs/` của tla-py).

Ngoài phạm vi: các tính năng cấp TLA+ của tla-ts vốn cài đặt lại TLC (tla-go dùng chính
TLC).
