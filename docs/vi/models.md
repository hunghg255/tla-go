# Viết model

Model là file Go bạn đưa cho tla-go. Đó là Go bình thường, biên dịch được
bằng `go build`, không có cú pháp riêng: tla-go đọc nó bằng `go/parser` và
`go/types`. Trang này nói tla-go đọc một model thế nào, để bạn tự viết được
model và hiểu đúng ý nghĩa của một lần kiểm qua.

## Một model hoàn chỉnh

```go
// account.go
package account

var balance = 3

//tla:values amount 1, 2
func Withdraw(amount int) {
	if balance < amount {
		return // not enough money: nothing happens
	}
	balance -= amount
}

//tla:values amount 1, 2
func Deposit(amount int) {
	if balance+amount > 3 {
		return // cap the balance so the search ends
	}
	balance += amount
}

func NeverOverdrawn() bool {
	return balance >= 0
}
```

```text
$ tla-go account.go
Checking account.go: 1 state variables, 2 actions, 1 invariants and checks, 0 properties, 1 initial states.
Model checking completed. No error has been found.
...
```

Đổi điều kiện trong `Withdraw` thành `if balance < 1` thì phép kiểm thất bại
sau hai lần gọi `Withdraw(2)`, với `balance = -1`.

tla-go tìm ba thứ trong package: trạng thái, action và quy tắc.

## Trạng thái: các biến cấp package

Mọi `var` cấp package đều thuộc trạng thái. Một trạng thái là một bộ giá trị
của tất cả các biến đó. Giá trị khởi tạo cho ra trạng thái đầu tiên, theo
đúng thứ tự khởi tạo của Go; `func init()` chạy sau đó, như trong Go (bản
dịch TLA+ không nhận `func init`, nên hãy ưu tiên giá trị khởi tạo).

`//tla:any` trên một biến không có giá trị khởi tạo sẽ bắt đầu phép kiểm một
lần từ mỗi giá trị của kiểu đó:

```go
//tla:any
var holder Owner // starts as each constant of type Owner
```

Model có thể là một file, nhiều file của một package, hoặc một thư mục (mọi
file `.go` không phải test trong đó). Biến lỗi
(`var ErrFull = errors.New("full")`) cũng là trạng thái; chúng không bao giờ
đổi nên không tốn gì.

## Action: hàm exported không trả kết quả

tla-go gọi mọi hàm exported không trả về gì, với mọi giá trị tham số, từ mọi
trạng thái, theo mọi thứ tự. Các hàm này là action.

- Lời gọi không thay đổi gì, như lệnh `return` sớm trong `Withdraw`, không
  được tính là một bước. Đó là cách bạn nói *khi nào* action được phép chạy.
- `tla.Assume(cond)` từ chối lời gọi khi `cond` sai: giống return sớm, nhưng
  đọc lên như một điều kiện tiên quyết.
- `panic` do chính model gây ra sẽ từ chối lời gọi, như thể nó chưa từng xảy
  ra. `--strict-panics` (hoặc `--crashes`) báo cả các panic này, trừ những
  cái action đã khai báo bằng `//tla:expected ErrX`. Panic mà model tự
  recover (`defer` và `recover`) thì không thuộc loại nào: lời gọi chạy tiếp
  như trong Go, và các thay đổi của nó được giữ lại.
- Lỗi runtime của Go (chỉ số ngoài phạm vi, ghi vào map nil, chia cho 0,
  dereference con trỏ nil) là bug và làm phép kiểm thất bại (exit 12).
- `//tla:max_calls N` cho action bắt đầu nhiều nhất N lần trong một chuỗi
  hành vi, dùng cho các request chỉ đến một số lần có hạn. Chỉ lời gọi nào là
  một bước mới được tính.
- Method, hàm không exported và hàm có trả giá trị là hàm phụ: action và quy
  tắc gọi chúng như Go bình thường.

## Quy tắc: điều phải luôn đúng

Hàm exported không có tham số và trả về `bool` là một quy tắc (TLA+ gọi là
invariant). tla-go kiểm nó ở mọi trạng thái. Nếu có lúc nào nó trả `false`,
bạn nhận được chuỗi lời gọi ngắn nhất dẫn tới đó. Nếu nó crash, phép kiểm
cũng thất bại.

> **Quy tắc là phần chỉ bạn mới viết được.** Code cho biết mọi thứ thay đổi
> *thế nào*, chứ không nói *đúng* nghĩa là gì. Hãy viết quy tắc thành một câu
> đơn giản trước ("số dư không bao giờ âm"), rồi mới viết thành Go.

Với quy tắc về tương lai ("job nào rồi cũng chạy xong") và quy tắc về từng
bước, xem [Tính chất](properties.md).

## tla-go thử những giá trị nào

tla-go không thể thử mọi `int` hay `string`, nên nó thử vài giá trị cho mỗi
kiểu:

| Kiểu | Giá trị được thử |
| --- | --- |
| `bool` | `false`, `true` |
| số nguyên | -3 đến 3 (`--int-range A..B`); kiểu không dấu bắt đầu từ 0 |
| số thực | -1, 0, 0.5, 1 |
| `string` | `""`, `"a"`, `"b"` (`--strings a,b,...`) |
| kiểu có tên với các hằng đã khai báo | đúng các hằng đó (cách viết enum trong Go) |
| struct, mảng | mọi tổ hợp của các trường hoặc phần tử |
| slice | `nil` và mọi slice dài tối đa `--max-len` (mặc định 2) |
| map | mọi map có tối đa `--max-len` key |
| con trỏ tới struct | `nil` và một con trỏ tới mỗi giá trị struct |
| còn lại | không thử: hãy cho tham số một kiểu có tên với các hằng, hoặc dùng `//tla:values` |

`//tla:values param v1, v2, ...` liệt kê chính xác các giá trị cho một tham
số, viết dưới dạng biểu thức hằng của Go:

```go
//tla:values amount 99, 100, 101
func Charge(amount int) { ... }
```

Kiểm qua nghĩa là không có gì sai **với các giá trị này**. Nếu code có một
ranh giới quan trọng, chẳng hạn giới hạn 100, hãy đưa nó vào `//tla:values`.

## Directive

Viết directive trong doc comment, ngay phía trên khai báo.

| Directive | Dùng trên | Ý nghĩa |
| --- | --- | --- |
| `//tla:values p v1, v2` | action | các giá trị cần thử cho tham số `p` |
| `//tla:max_calls N` | action | bắt đầu nhiều nhất N lần trong một chuỗi hành vi |
| `//tla:expected ErrX` | action | với `--strict-panics`, panic mang `ErrX` (`errors.Is`) sẽ từ chối lời gọi |
| `//tla:fair`, `//tla:strong_fair` | action | fairness, xem [Tính chất](properties.md) |
| `//tla:eventually`, `//tla:always_eventually`, `//tla:eventually_always`, `//tla:leads_to Q` | quy tắc | tính chất về tương lai |
| `//tla:always` | quy tắc | quy tắc cho từng bước; `tla.Old(x)` là `x` trước bước đó |
| `//tla:constraint` | quy tắc | không khám phá tiếp từ trạng thái mà nó sai |
| `//tla:any` | var | bắt đầu từ mọi giá trị của kiểu |
| `//tla:ignore` | func | không kiểm |

`tla-go --explain model.go` in ra, dưới dạng JSON, biến nào là trạng thái, hàm
nào là action, quy tắc hay tính chất, mỗi action có bao nhiêu bộ tham số, và
vì sao có thứ bị bỏ qua.

## Mẹo

- **Dùng input thực tế.** Lỗi cần một input mà không caller thật nào gửi thì
  không phải bug thật. Hằng có tên và `//tla:values` giúp input sát thực tế.
- **Đưa cả lỗi và retry vào.** Phần lớn bug thật xảy ra khi một việc hỏng giữa
  chừng rồi được thử lại: hãy mô hình hoá sự cố thành một action.
- **Bảo đảm quy tắc có thể sai.** Cố tình làm hỏng code và xem tla-go có bắt
  được không. Một quy tắc chưa từng thấy thất bại thì không chứng minh gì.
- **Giữ model nhỏ.** Mỗi giá trị thêm vào sẽ nhân khối lượng công việc lên.
  Hai user và ba mức tiền thường là đủ để tìm ra bug.
- **Giữ số trạng thái hữu hạn.** Bộ đếm chỉ tăng sẽ sinh trạng thái mới mãi
  mãi. Hãy chặn trên nó như `Deposit` ở trên, hoặc dùng `//tla:max_calls` hay
  `//tla:constraint`. Nếu không, phép tìm kiếm dừng ở `--max-states` và báo là
  chưa xong (exit 2).

## Những phần của Go mà tla-go chạy được

Xem [Hỗ trợ Go](go-support.md) để có danh sách đầy đủ. Tóm tắt: int, float,
bool, string, struct, mảng, slice, map, con trỏ tới struct, method, interface, generics, điều
khiển luồng (`if`, `for`, `range`, `switch`, type switch, label, `defer`), `errors`,
`fmt.Sprintf`/`Errorf` với `%w`, các hàm thông dụng của `strings`, `strconv`,
`slices` và `sort`, `sync.Mutex`, giá trị hàm và closure, channel, `select`,
lệnh `go`, `sync.WaitGroup` và timer ([Channel và goroutine](channels.md)).
Chưa có: `sync.Cond`, `context`, import package của chính bạn.
