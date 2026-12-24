# Tính đồng thời và code thật

Phần lớn bug thật không nằm trong một hàm. Chúng xảy ra khi hai request chạy
cùng lúc, hoặc khi một lời gọi hỏng giữa chừng. Trang này cho thấy tla-go tìm
các bug đó ra sao, và kiểm lại mỗi phản ví dụ trên code thật đã biên dịch của
bạn thế nào.

## Hai request cùng lúc

Hai request cùng đọc một bộ đếm, chờ, rồi ghi lại giá trị cộng một:

```go
package lostupdate

import "github.com/hunghg255/tla-go/tla"

var count, started, finished int

func Increment() {
	if started == 2 {
		return
	}
	started++
	seen := count
	tla.Yield() // another request can run here
	count = seen + 1
	finished++
}

func CountsEveryIncrement() bool {
	return count == finished
}
```

```text
$ tla-go examples/lostupdate/lostupdate.go
Error: Invariant CountsEveryIncrement is violated.
...
State 3: <Increment() [task 2]>
  count = 0
  started = 2
  finished = 0
  (Increment() [task 1] paused at line 14)
  (Increment() [task 2] paused at line 14)

State 4: <Increment() resumes [task 1]>
  count = 1
  started = 2
  finished = 1
  (Increment() [task 2] paused at line 14)

State 5: <Increment() resumes [task 2]>
  count = 1
  started = 2
  finished = 2
...
Replay it: tla-go examples/lostupdate/lostupdate.go --replay 'Increment(); Increment(); resume 1; resume 2'
Replayed on the compiled Go code: it reaches the same states.
```

Cả hai request đều đọc `0` trước khi có ai ghi, nên mất một lần tăng.

Cách tla-go chạy các lời gọi đồng thời:

- Mỗi lời gọi action là một request. Lời gọi chạy cho đến khi return hoặc gặp
  `tla.Yield()`, tại đó nó tạm dừng và trở thành một *task*. Mặc định tla-go
  chạy tối đa hai lời gọi cùng lúc; `--max-tasks` đổi số này.
- Ở mỗi lần dừng, tla-go thử cho mọi lời gọi khác bắt đầu hoặc chạy tiếp
  trước, và giữ lại biến cục bộ, vị trí vòng lặp và các lệnh `defer` của task.
- Trong trace, `[task 1]` và `[task 2]` phân biệt các lời gọi, `resumes`
  nghĩa là lời gọi chạy tiếp sau khi dừng, và các dòng trong ngoặc đơn liệt kê
  những lời gọi đang dở cùng chỗ mỗi cái đang dừng.

Đặt `tla.Yield()` ở nơi code thật nhường quyền chạy: một lời gọi I/O, một lượt
mạng, một lần nhận từ channel, khoảng giữa hai câu lệnh database.
`tla.Yield` chỉ được đứng như một câu lệnh của chính action (không nằm trong
hàm phụ hay quy tắc).

## Sửa bằng mutex

`sync.Mutex` cấp package hoạt động như trong Go: `Lock` chặn khi lời gọi khác
đang giữ khoá, `Unlock` nhả khoá, `TryLock` cho biết có lấy được khoá không.
Giữ khoá suốt từ lúc đọc đến lúc ghi thì phép kiểm qua:

```go
var mu sync.Mutex

func Increment() {
	if started == 2 {
		return
	}
	started++
	mu.Lock()
	seen := count
	tla.Yield()
	count = seen + 1
	mu.Unlock()
	finished++
}
```

`defer mu.Unlock()` cũng chạy được. Lời gọi bị chặn ở `Lock` hiện là
`waiting for a mutex`. Với `--check-deadlock`, hai lời gọi chờ mutex của nhau
là một deadlock (exit 11).

### sync.RWMutex

`sync.RWMutex` chạy đúng như package sync chạy nó. Người đọc (`RLock`,
`RUnlock`) dùng chung khoá; người ghi (`Lock`, `Unlock`) giữ khoá một mình.
`TryLock` và `TryRLock` cũng chạy được. Go ưu tiên người ghi: khi đã có người
ghi chờ, một `RLock` mới phải chờ sau nó, kể cả khi chỉ có người đọc đang giữ
khoá. Vì vậy lời gọi lấy `RLock` hai lần (trực tiếp, hoặc qua một hàm phụ có
khoá) có thể deadlock với một người ghi chen vào giữa.
[rw_recursive.go](../../testdata/models/rw_recursive.go) tìm ra điều đó:

```text
State 4: <Report() resumes [task 1]>
  mu = rwmutex(1 reader, a writer waiting, 1 reader waiting)
  (Report() [task 1] blocked in RWMutex.RLock at line 23)
  (Bump() [task 2] blocked in RWMutex.Lock at line 31)
```

Khoá được in là `unlocked`, `write-locked`, `rwmutex(2 readers)`, hoặc
`rwmutex(1 reader, a writer waiting)`. `RUnlock` hay `Unlock` một khoá không
được giữ là lỗi nghiêm trọng (exit 12, `runtime`). `RLock` và `Lock` chỉ chặn
được khi đứng như câu lệnh của một action hay goroutine. Trong hàm phụ, chúng
chạy được khi không phải chờ. `&mu` và tham số `*sync.RWMutex` chỉ cùng một
khoá. `RLocker` chưa được hỗ trợ.

Trace có `RWMutex` cũng được chạy lại trên code đã biên dịch, trừ khi có lời
gọi trong trace đang bị chặn.

### Khoá trong struct

Khoá có thể là một trường (`c.mu.Lock()`) hoặc được nhúng (embedded), theo giá
trị hay con trỏ, ở bất kỳ độ sâu nào (`c.Lock()` trên
`struct{ sync.Mutex; ... }`). `sync.RWMutex` và `sync.WaitGroup` cũng vậy.

Copy một struct là copy cả khoá của nó, như trong Go: bản sao là một khoá
riêng. Vì thế method có value receiver sẽ khoá một bản sao và không ngăn được
ai. [embed_copied_lock.go](../../testdata/models/embed_copied_lock.go) tìm ra bug
đó. Phép kiểm dừng với `unsupported` khi phải so sánh hai struct có khoá, dùng
struct đó làm key của map, dùng bản sao của một `RWMutex` hay `WaitGroup` được
copy lúc đang có lời gọi bị chặn trên nó, hoặc gán đè lên một khoá đang chặn
lời gọi khác.

## Số request có hạn

`//tla:max_calls N` cho action bắt đầu nhiều nhất N lần, nên bạn không cần bộ
đếm `started` trong trạng thái:

```go
//tla:max_calls 2
func Increment() {
	seen := count
	tla.Yield()
	count = seen + 1
	finished++
}
```

Chỉ lời gọi nào là một bước mới được tính. Trace hiện
`(Increment() started 2 of 2 times)`.

## Replay: mọi phản ví dụ, trên code đã biên dịch

tla-go chạy model bằng trình thông dịch của riêng nó, nên sau mỗi vi phạm an
toàn (một quy tắc, một quy tắc cho từng bước, một lần crash hay deadlock), nó
kiểm lại trace trên Go thật. Nó dựng các file của model thành một chương trình
với một hàm `main` nhỏ, hàm này:

1. đặt các biến `//tla:any` về trạng thái đầu của trace;
2. thực hiện từng lời gọi trong trace, mỗi lời gọi trong goroutine riêng, và
   dừng goroutine đó ở `tla.Yield()` đúng chỗ trace dừng (qua một hook lập lịch
   trong package `tla`);
3. sau mỗi bước, in ra mọi biến cấp package;
4. cuối cùng, thực hiện lời gọi gây lỗi, hoặc tính lại quy tắc bị phá vỡ.

tla-go so từng trạng thái với trace. Nếu khớp, nó in
`Replayed on the compiled Go code: it reaches the same states.` Nếu không
khớp, đó là bug của tla-go: nó nói rõ hai bên lệch từ đâu và thoát với mã 4.

Replay cần lệnh `go`. Nó được bỏ qua, có kèm lý do, khi không có `go`, khi
model không dựng được thành chương trình, hoặc khi có lời gọi trong trace đang
chờ mutex (không thể dừng một goroutine bị chặn ở một điểm chọn trước).
`--no-replay` tắt nó đi.

## Chạy một lịch: `--replay`

Mọi vi phạm an toàn đều kết thúc bằng dòng `Replay it:`. Lịch chạy trong đó là
trace viết dưới dạng các lời gọi:

```text
init 0; Transfer("alice", "bob", -3); resume 1
```

- `init K` chọn trạng thái đầu thứ K (bỏ đi khi chỉ có một);
- một lời gọi khởi động action với các tham số đó (bất kỳ hằng Go nào, kể cả
  ngoài các giá trị mà phép kiểm thử);
- `resume N` chạy tiếp `[task N]`;
- `tick` cho thời gian trôi một bước đồng hồ ([Thời gian logic](time.md)).

`tla-go model.go --replay '<schedule>'` chỉ chạy các bước đó, kiểm quy tắc sau
mỗi bước, in trace, rồi chạy lại trên code đã biên dịch. Hãy sửa code rồi chạy
lại đúng lịch cũ để xác nhận: bước nào mà code đã sửa không còn thực hiện (nó
không đổi gì, bị từ chối, hoặc task của nó không còn) sẽ được bỏ qua và ghi
chú lại, và lần chạy qua khi không quy tắc nào bị phá.

```text
$ tla-go examples/bank/bank.go --replay 'Transfer("alice", "bob", 9); Transfer("alice", "bob", 1)'
The schedule ran to its end. No error has been found.
...
Step 1 of the schedule (Transfer("alice", "bob", 9)) is skipped: it changes nothing.
```

## Chế độ crash: báo mọi panic

Đôi khi bạn chưa có quy tắc nào, chỉ muốn biết code có crash được không. Lỗi
runtime của Go luôn làm phép kiểm thất bại. `--crashes` (giống
`--strict-panics`) còn báo cả panic do chính code của bạn gây ra, kể cả khi
không có quy tắc nào. Một số panic là có chủ đích; hãy khai báo chúng bằng lỗi
mà chúng mang theo:

```go
var ErrInsufficient = errors.New("insufficient funds")

//tla:expected ErrInsufficient
func Withdraw(amount int) {
	if amount > balance {
		panic(ErrInsufficient)
	}
	balance -= amount
}
```

hoặc trên dòng lệnh: `tla-go model.go --crashes --expect ErrInsufficient`.
Panic khớp khi `errors.Is(value, ErrInsufficient)`, nên
`panic(fmt.Errorf("withdraw: %w", ErrInsufficient))` cũng khớp. Panic mà code tự
recover thì không bị báo. Lỗi runtime vẫn là lỗi runtime khi một lời gọi `defer`
chỉ panic lại với giá trị khác.

## Chưa hỗ trợ

- `sync.Cond`: dùng channel hoặc `sync.WaitGroup`
  ([Channel và goroutine](channels.md)), hoặc biến mỗi lời gọi đồng thời thành
  một action và đánh dấu chỗ dừng bằng `tla.Yield`.
- Tiêm lỗi (`tla.environment`, `--max-faults` của tla-py): hãy mô hình hoá sự
  cố thành một action, hoặc một tham số chọn kết quả.
- `context` và `time.AfterFunc`. Timer, `time.Now` và `time.Sleep` chạy trên
  đồng hồ logic ([Thời gian logic](time.md), [timer](channels.md#timers)).
- Kiểm code nằm ở package khác trong module của bạn: hãy copy hàm vào model,
  hoặc viết model ngay trong package đó.

Kế hoạch nằm ở trang [So sánh](parity.md).
