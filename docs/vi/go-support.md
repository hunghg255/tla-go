# Hỗ trợ Go

tla-go có hai engine, và chúng nhận những phần khác nhau của Go.

- **Engine gốc** (mặc định) chạy model trong một trình thông dịch xây trên
  `go/types`. Nó nhận phần lớn những gì một máy trạng thái viết bằng Go cần.
- **Bộ dịch TLA+** (`--engine tlc`, `--emit-tla`, `--frame`) nhận ít hơn. Khi
  không dịch được, nó chỉ ra dòng và nói vì sao (exit 3 với `--engine tlc`; chỉ
  là cảnh báo với `--frame` hoặc `--emit-tla`, và phép kiểm vẫn chạy bằng engine
  gốc).

Khi gặp phần Go không chạy được, cả hai engine đều dừng và chỉ ra dòng. Chúng
không bao giờ đoán. `tla-go --explain` liệt kê những gì được kiểm.

## Engine gốc

| Phần | Được hỗ trợ |
| --- | --- |
| Kiểu | `bool`, mọi kiểu số nguyên (tràn vòng như Go, cả không dấu), `float32`/`float64`, `string`, struct, mảng, slice, map, con trỏ tới struct, kiểu có tên và các hằng của nó, interface (`error`, `any`, của bạn, cả loại nhúng), `sync.Mutex` |
| Câu lệnh | `if` (có init), `for` (ba mệnh đề, một điều kiện, vô hạn), `range` trên int, slice, mảng, string và map, `switch` (có init, không tag, `fallthrough`), type switch, type assertion (`x.(T)` và `v, ok := x.(T)`), label với `break`/`continue`, `return` (cả kết quả có tên), `defer` (mọi lời gọi), `:=`, `=`, `op=`, `++`/`--`, gán nhiều biến |
| Hàm | hàm và method (value và pointer receiver) khai báo trong model, hàm và kiểu generic, hàm phụ variadic, nhiều kết quả, `func init()`; giá trị hàm: function literal (closure), hàm đã khai báo và method value dùng như giá trị, biến, trường, phần tử slice và kết quả có kiểu hàm, gọi chúng, `defer func() {...}()` |
| Builtin | `len`, `cap`, `append`, `delete`, `clear`, `make`, `new`, `copy`, `min`, `max`, `panic`, `recover`, `print`, `println` |
| `strings` | `Contains`, `HasPrefix`, `HasSuffix`, `Index`, `LastIndex`, `IndexByte`, `LastIndexByte`, `Cut`, `Compare`, `ContainsRune`, `ContainsAny`, `ToUpper`, `ToLower`, `TrimSpace`, `Trim`, `TrimPrefix`, `TrimSuffix`, `Repeat`, `Replace`, `ReplaceAll`, `Count`, `EqualFold`, `Split`, `Fields`, `Join` |
| `strconv` | `Itoa`, `Atoi`, `FormatInt`, `Quote` |
| `errors`, `fmt` | `errors.New`, `errors.Is`, `errors.As`, `errors.Unwrap`, kiểu lỗi của riêng bạn, `fmt.Errorf` (với `%w`), `fmt.Sprintf`, `Sprint`, `Sprintln`, `Print*` (các verb `%v %s %w %q %d %x %X %o %b %c %U`) |
| `slices`, `sort` | `slices.Contains`, `Index`, `Sort`, `Reverse`, `Max`, `Min`, `SortFunc`, `SortStableFunc`, `IndexFunc`, `ContainsFunc`; `sort.Ints`, `sort.Strings`, `sort.Slice`, `sort.SliceStable` |
| `cmp` | `Compare`, `Less`, `Ordered` |
| `sync` | `Mutex`, `RWMutex` và `WaitGroup`: biến, trường, trường nhúng và con trỏ |
| `tla` | `Yield`, `Assume`, `Old` |

Những điểm ngữ nghĩa cần biết:

- **Slice dùng chung mảng như trong Go**, cả qua nhiều bước: `append` trong
  phạm vi capacity sẽ ghi đè thứ mà slice khác đang thấy. Capacity tăng đúng như
  runtime của Go tăng. Nhưng capacity không dùng để phân biệt trạng thái, và
  `nil` so với rỗng cũng vậy (cả hai in là `nil`): khi hai đường dẫn tới các
  trạng thái chỉ khác ở đó, tla-go đi tiếp từ đường đầu tiên.
- **`fmt` in ra đúng như Go in**, kể cả method `String` và `Error`. Nó dừng với
  `unsupported` ở chỗ Go in một địa chỉ (con trỏ nằm trong struct), và ở `%T`,
  `%p` và `%#v`.
- **Interface giữ kiểu của thứ nó chứa**, như trong Go. Lời gọi method chạy
  method của kiểu được chứa. `UserID(1)` và `OrderID(1)` khác nhau trong một
  `any`, kể cả khi làm key của map. Con trỏ nil nằm trong interface không phải
  là interface nil: trace in nó là `(*T)(nil)`. Gọi method của một interface
  nil, `x.(T)` sai kiểu, so sánh hai interface chứa slice và dùng interface như
  vậy làm key của map đều là lỗi runtime. Trace ghi rõ kiểu ở chỗ chỉ nhìn giá
  trị thì không biết: `int64(3)`, `UserID(1)`.
- **Kiểu lỗi của riêng bạn** dùng được với `errors.Is` (method `Is` và `Unwrap`
  của chúng được gọi) và `errors.As(err, &x)`. Method `As`, `Unwrap` trả về
  nhiều lỗi và `errors.Join` chưa được hỗ trợ.
- **Generics chạy với đúng kiểu được dùng.** Constraint, type argument viết ra
  hay để Go tự suy ra, và method của kiểu generic đều dùng được. `Pair[int, int]`
  và `Pair[int, int8]` là hai kiểu, kể cả khi nằm trong interface; trace in cả hai
  là `Pair{...}`. Hàm generic không bao giờ là action hay quy tắc, vì không có gì
  cho biết phải thử kiểu nào: hãy gọi nó từ một action, như
  `func PushInt(n int) { push(&stack, n) }`.
- **Aliasing được giữ.** Hai tên của cùng một map hay một struct (qua con trỏ)
  thấy thay đổi của nhau, cả qua nhiều bước.
- **Map được duyệt theo thứ tự key**, không ngẫu nhiên. Bug cần thứ tự map ngẫu
  nhiên của Go sẽ không được tìm ra; hãy sắp xếp key trong code nếu thứ tự quan
  trọng.
- **Con trỏ và error làm key của map** được phân biệt theo danh tính, như trong
  Go, dù đứng riêng, nằm trong struct hay trong interface. Chúng không có thứ tự,
  nên `range` đi theo nội dung chúng trỏ tới, rồi theo lúc được thêm vào. tla-go
  dừng với `unsupported` ở key NaN, và ở key chứa channel, timer hoặc khoá.
- **Số nguyên tràn vòng** theo kích thước của kiểu, như trong Go. Chia số nguyên
  cho 0 là lỗi runtime.
- **Closure bắt biến, không bắt giá trị**, như trong Go: closure và hàm tạo ra
  nó cùng đổi một biến, cả qua nhiều bước (closure giữ trong biến trạng thái có
  thể đổi biến cục bộ của một lời gọi đang dừng ở `tla.Yield`). Mỗi vòng của
  `for` có biến lặp riêng (Go 1.22). Gọi một hàm nil là lỗi runtime.
- **Panic chạy các lời gọi `defer`**, và `recover` chặn nó như trong Go: chỉ
  trong chính hàm được `defer`, không phải trong hàm mà nó gọi. Những thay đổi
  trước khi panic được giữ lại. Lỗi runtime được recover thành một `error` với
  đúng nội dung của Go (`runtime error: index out of range [5] with length 3`).
  Không gì recover được lỗi fatal (unlock một mutex chưa khoá) hay `tla.Assume`.
  tla-go dừng với `unsupported` ở chỗ nội dung không chắc chắn (nội dung của
  `panic(nil)` tuỳ phiên bản Go), và ở các kiểu
  riêng của runtime (`*runtime.TypeAssertionError`).
- **Sắp xếp bằng hàm so sánh dùng chính sort của Go.** `slices.SortFunc`,
  `sort.Slice` và các dạng stable chạy code của thư viện chuẩn, nên các phần tử
  bằng nhau có cùng thứ tự, và hàm được gọi cùng số lần, như trong chương trình
  đã biên dịch.
- **Giá trị hàm được in bằng tên** trong trace: `func double`,
  `func (*Counter).Inc` cho method value, `func literal` cho closure. Hai trạng
  thái khác nhau khi hàm của chúng khác nhau, hoặc closure của chúng bắt các
  biến hay giá trị khác nhau.

- **Channel, `select`, lệnh `go`, `sync.WaitGroup` và timer** chạy như runtime
  của Go và package sync, theo mọi thứ tự goroutine có thể chạy
  ([Channel và goroutine](channels.md)). Chỉ có ở engine gốc.

`sync.RWMutex` cũng chạy, với luật ưu tiên người ghi của Go
([Tính đồng thời](concurrency.md#syncrwmutex)).

Khoá và wait group dùng được dưới dạng biến, trường của struct, trường nhúng và
qua con trỏ.

Đặc tả Go để ngỏ một thứ tự: trong `n += f()` hay `n + f()`, khi `f` thay đổi
`n`, tla-go đọc `n` trước, còn trình biên dịch Go thường gọi `f` trước. Viết
`d := f(); n += d` để cố định thứ tự. Với `xs[9] + f()` trong một hàm có recover
cũng vậy: chỉ số có thể panic trước hoặc sau khi `f` chạy.

Engine gốc được fuzz so với trình biên dịch Go: các chương trình ngẫu nhiên chạy
trên cả hai, và mọi biến phải khớp sau mỗi bước
([Cách hoạt động](how-it-works.md#checked-against-the-compiler)).

Chưa hỗ trợ: `sync.Cond`, `context`, `time.AfterFunc`, lệnh nhận nằm trong biểu
thức, hàm thư viện dùng như giá trị (`strings.Map(unicode.ToUpper, s)`), method
expression (`T.M`), tham số action có kiểu hàm (không có tập mọi hàm để thử),
tham số action có kiểu interface mà không có `//tla:values`, khoá dùng qua
interface (`sync.Locker`), `goto`, gọi tới package ngoài danh sách trên (kể cả package
của bạn), phần còn lại của `time` ngoài đồng hồ và timer (bên dưới),
`math/rand`.

## Thời gian

`time.Now`, `Since`, `Until`, `Sleep`, `time.Time` và `time.Duration` chạy trên
một đồng hồ logic do tla-go điều khiển: xem [Thời gian logic](time.md). Method
của `Time` và `Duration` là của chính package time. Timer (`time.After`,
`NewTimer`, `NewTicker`) chạy trên cùng đồng hồ. `time.Unix`, `time.Date`,
`AddDate`, `Format` và `Parse` chưa được hỗ trợ. Bộ dịch TLA+ nhận duration
(chúng là int) nhưng không nhận đồng hồ hay `time.Time`.

## Bộ dịch TLA+

Bộ dịch bao gồm những gì engine gốc làm được, trừ:

- số thực, so sánh thứ tự string, range trên string, slice ba chỉ số, slice dùng
  chung mảng (ở đó chúng là giá trị); đổi một map hay slice qua biến cục bộ dùng
  chung nó với biến khác (`m := all; m[k] = v`; tham số mà hàm không gán lại thì
  được); số nguyên lớn hơn `int64` lớn nhất;
- con trỏ, trừ pointer receiver của method (được dịch thành bí danh của biến mà
  nó trỏ tới);
- `recover`, và `defer`, trừ `defer mu.Unlock()` trong thân của chính action;
- `tla.Yield` trong vòng lặp hay switch, hoặc trong hàm phụ (hãy đặt nó trong
  code tuần tự hoặc nhánh `if` của chính action);
- `mu.Lock()` trong vòng lặp; `break`/`continue` có label;
- hàm variadic; giá trị lỗi và các hàm `strings`, `strconv`, `fmt`, `slices` và
  `sort`;
- giá trị hàm (closure, hàm giữ trong biến hay trường);
- interface, type switch và type assertion;
- `func init()`;
- đồng hồ logic và `time.Time` (duration là int nên dịch được);
- tràn số nguyên (số nguyên TLA+ không tràn), và hằng vượt 32 bit (số nguyên của
  TLC là 32 bit).

Go ứng với TLA+ như sau: struct là record, slice và mảng là sequence, map là
function (`MapGet`, `MapSet`, `MapDel`), `/` và `%` số nguyên là `GoDiv`/`GoMod`
(cắt về 0, như trong Go), mỗi hàm phụ là một operator, mỗi vòng lặp là một
operator `LET RECURSIVE`, và mỗi lời gọi đang dừng ở `tla.Yield` là một record
`[id, act, args, pc, locals]` trong sequence `tasks`.
