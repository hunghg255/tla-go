# Tính chất

Một quy tắc trong [Viết model](models.md) nói rằng trạng thái xấu không bao
giờ xảy ra: "số dư không bao giờ âm". Có những cam kết lại nói về tương lai:
"job nào rồi cũng chạy xong", "tin nhắn rồi sẽ được gửi tới". Test không kiểm
được những điều này vì test nào cũng phải dừng. tla-go thì được, bằng các
directive trên trang này.

## Ví dụ ngắn nhất: một job phải chạy xong

```go
package job

type Status string

const (
	Queued  Status = "queued"
	Running Status = "running"
	Done    Status = "done"
)

var status = Queued

func Start() {
	if status != Queued {
		return
	}
	status = Running
}

func Finish() {
	if status != Running {
		return
	}
	status = Done
}

//tla:eventually
func Finishes() bool {
	return status == Done
}
```

```text
$ tla-go examples/job/job.go
Error: Temporal property Finishes was violated.
Error: The following behavior constitutes a counter-example:
State 1: <Initial predicate>
  status = "queued"

State 2: Stuttering
```

`Stuttering` nghĩa là từ đó không còn gì xảy ra nữa. Trong file không có gì
nói rằng `Start` hay `Finish` sẽ được gọi, nên một job nằm yên mãi mãi là một
lần chạy hợp lệ.

## Fairness: nói rõ action nào chắc chắn sẽ xảy ra

Một action là *fair* (công bằng) khi hệ thống cam kết chạy nó mỗi khi có thể.
Đánh dấu cả hai action bằng `//tla:fair` thì phép kiểm qua, với 3 trạng thái
khác nhau. Chỉ đánh dấu `Finish` thì vẫn thất bại: không có gì bảo đảm `Start`
được gọi.

Chỉ đánh dấu fair ở nơi hệ thống thật có cam kết đó. Một scheduler biết retry
thì có. Một người dùng có thể chẳng bao giờ bấm nút thì không.

## Tất cả directive

| Directive | Hàm phải... |
| --- | --- |
| `//tla:eventually` | trả `true` vào một lúc nào đó |
| `//tla:always_eventually` | trả `true` hết lần này đến lần khác, mãi mãi |
| `//tla:eventually_always` | trả `true` từ một lúc nào đó trở đi, mãi mãi |
| `//tla:leads_to Other` | được theo sau bởi `Other()` trả `true`, mỗi khi nó trả `true` |
| `//tla:always` | trả `true` ở mọi bước; `tla.Old(x)` đọc `x` trước bước đó |
| `//tla:fair`, `//tla:strong_fair` | (trên action) chạy khi có thể; xem bên dưới |
| `//tla:constraint` | trả `true` ở mọi trạng thái mà phép tìm kiếm đi tiếp từ đó |

Một tính chất không có tham số và trả về `bool`. `Other` trong `leads_to` có
thể là hàm phụ không exported. Nếu một tính chất crash vì lỗi runtime của Go,
phép kiểm thất bại, giống như với quy tắc.

## Strong fairness: action liên tục bị tắt

`//tla:fair` áp dụng cho action mà từ một lúc nào đó có thể chạy liên tục
không gián đoạn. Nó không áp dụng cho action cứ bị các bước khác tắt đi:

```go
package flap

type Server string

const (
	Up   Server = "up"
	Down Server = "down"
)

var server = Up
var isSent = false

//tla:fair
func Flap() {
	if server == Up {
		server = Down
	} else {
		server = Up
	}
}

//tla:fair
func Send() {
	if server == Down || isSent {
		return
	}
	isSent = true
}

//tla:eventually
func Delivers() bool {
	return isSent
}
```

```text
$ tla-go examples/flap/flap.go
Error: Temporal property Delivers was violated.
Error: The following behavior constitutes a counter-example:
State 1: <Initial predicate>
  server = "up"
  isSent = false

State 2: <Flap()>
  server = "down"
  isSent = false

Back to state 1: <Flap()>
```

`Back to state 1` nghĩa là lần chạy lặp mãi: server cứ lên rồi xuống, và
`Send` không bao giờ được gọi lúc server đang chạy. Đánh dấu `Send` bằng
`//tla:strong_fair` thì phép kiểm qua. Strong fairness cam kết sẽ có lời gọi
khi action có thể chạy hết lần này đến lần khác, dù có gián đoạn ở giữa.

Fairness áp dụng riêng cho từng bộ tham số: `//tla:fair` trên `Send(to Peer)`
làm `Send(A)` và `Send(B)` mỗi cái đều fair. Với lời gọi đang dừng ở
`tla.Yield`, fairness cũng bao gồm việc chạy tiếp nó.

## Trạng thái này dẫn tới trạng thái kia

```go
func isDone() bool { return status == Done }

//tla:leads_to isDone
func IsRunning() bool { return status == Running }
```

Khi cả hai action đều fair, phép kiểm qua: mọi trạng thái mà job đang chạy đều
được theo sau bởi một trạng thái mà job đã xong.

## Quy tắc cho từng bước

Quy tắc `//tla:always` đọc trạng thái sau bước như bình thường, và đọc trạng
thái trước đó bằng `tla.Old`:

```go
var count = 0

//tla:values by 1, 2
func Step(by int) {
	if count < 4 {
		count += by
	}
}

func Reset() {
	if count == 5 {
		count = 0
	}
}

//tla:always
func NeverDecreases() bool {
	return count >= tla.Old(count)
}
```

```text
Error: Action property NeverDecreases is violated.
...
State 5: <Reset()>
  count = 0
```

Con trỏ, channel và error giữ nguyên danh tính qua bước:
`tla.Old(leader) == leader` đúng khi `leader` vẫn trỏ tới cùng một đối tượng, kể
cả khi các trường của nó đã đổi. `tla.Old(leader).Term` là giá trị của trường đó
trước bước.

Bước cuối cùng là bước phá vỡ quy tắc. Trong model có `tla.Yield`, một bước là
một đoạn của lời gọi nằm giữa hai lần yield.

## Giới hạn tìm kiếm bằng constraint

`//tla:constraint` không kiểm gì cả. Nó cho tla-go biết dừng tìm ở đâu:

```go
var count = 0

func Increment() { count++ }

//tla:constraint
func Small() bool { return count < 3 }

func NotNegative() bool { return count >= 0 }
```

Phép kiểm qua với 3 trạng thái khác nhau (`count` là 0, 1 hoặc 2). Như trong
TLC, trạng thái mà constraint cắt (`count = 3`) vẫn được kiểm với các quy tắc,
nhưng phép tìm kiếm không đi tiếp từ đó và nó không được đếm. Một bug cần
`count = 4` nằm ngoài phạm vi tìm kiếm: hãy nói rõ mỗi constraint bỏ qua
điều gì.

## tla-go kiểm các tính chất này thế nào

TLC kiểm bản dịch (`--engine tlc`): mỗi tính chất thành một `PROPERTY` của
TLA+ (`<>P`, `[]<>P`, `<>[]P`, `P ~> Q`, và `[][A]_vars` cho `//tla:always`),
fairness thành `WF_vars` hoặc `SF_vars` của việc bắt đầu và chạy tiếp từng
action trong `Spec`, và mỗi constraint thành một `CONSTRAINT`.

Engine gốc dựng cùng đồ thị trạng thái và với mỗi tính chất, tìm một chu trình
fair phá vỡ nó: giữ lại các trạng thái mà phản ví dụ có thể ở lại, chia chúng
thành các thành phần liên thông mạnh (Tarjan), rồi kiểm fairness của từng
thành phần bằng thuật toán chu trình fair của Emerson và Lei (bỏ các trạng
thái bật một action strongly fair mà không bao giờ chạy nó, rồi chia lại). Nó
vào thành phần fair đầu tiên bằng đường đi ngắn nhất rồi lặp trong đó, hoặc
đứng yên khi không có gì bắt buộc phải xảy ra.
