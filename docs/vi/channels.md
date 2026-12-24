# Channel, goroutine và timer

tla-go chạy channel, `select`, lệnh `go`, `sync.WaitGroup` và timer đúng như
runtime của Go. Nó còn thử mọi thứ tự mà các goroutine có thể chạy. Engine gốc
chạy được chúng; bộ dịch TLA+ và replay thì không
(xem [bên dưới](#what-the-check-does-not-do)).

## Model đầu tiên

```go
package pool

import "sync"

var mu sync.Mutex
var results []int
var returned = false

func worker(jobs <-chan int) {
	for j := range jobs {
		mu.Lock()
		results = append(results, j)
		mu.Unlock()
	}
}

//tla:max_calls 1
func Run() {
	jobs := make(chan int)
	go worker(jobs)
	go worker(jobs)
	jobs <- 1
	jobs <- 2
	close(jobs)
	returned = true
}

func AllDone() bool { return !returned || len(results) == 2 }
```

Đây là [chan_pool_bug.go](../../testdata/models/chan_pool_bug.go). `Run` phát job
đi nhưng không chờ worker, nên nó có thể return trước khi worker làm xong:

```text
Error: Invariant AllDone is violated.
Error: The behavior up to this point is:
State 1: <Initial predicate>
  mu = unlocked
  results = nil
  returned = false

State 2: <Run() [task 3]>
  mu = unlocked
  results = nil
  returned = false
  (go worker(chan) [task 1] not started at line 25)
  (go worker(chan) [task 2] not started at line 26)
  (Run() [task 3] blocked in a send at line 27)
  (Run() started 1 of 1 times)

State 3: <go worker(chan) starts [task 1]>
  mu = unlocked
  results = [1]
  returned = false
  (go worker(chan) [task 1] blocked in a receive at line 15)
  (go worker(chan) [task 2] not started at line 26)
  (Run() [task 3] ready to go on after its send at line 27)
  (Run() started 1 of 1 times)

State 4: <Run() resumes [task 3]>
  mu = unlocked
  results = [1]
  returned = true
  (go worker(chan) [task 1] ready to go on after its receive at line 15)
  (go worker(chan) [task 2] not started at line 26)
  (Run() started 1 of 1 times)
Replay it: tla-go testdata/models/chan_pool_bug.go --replay 'Run(); resume 1; resume 3'
```

Cách sửa là chờ các worker, bằng `sync.WaitGroup`
([wg_wait.go](../../testdata/models/wg_wait.go)) hoặc bằng một channel `done` mà
mỗi worker gửi vào khi xong
([chan_pool_done.go](../../testdata/models/chan_pool_done.go)). Cả hai đều qua.

## Các bước diễn ra thế nào

Một lời gọi chạy cho đến khi xong hoặc bị chặn. Điều này đúng với action, lời
gọi được chạy tiếp và goroutine. Lời gọi khác chỉ có thể chạy ở điểm đó, giống
như ở `tla.Yield()`.

- **`go f(x)`** tính `f` và `x` ngay lúc đó, như Go. Nó khởi động một
  goroutine, là một task riêng. Task chạy từ câu lệnh đầu tiên ở một bước sau
  đó, `go f(x) starts [task N]`. Có thể khởi động goroutine trong action,
  trong goroutine khác, trong hàm phụ hoặc trong `func init()`.
- **Lệnh gửi hay nhận nào hoàn tất được thì hoàn tất ngay.** Gửi cho một người
  nhận đang chờ là trao giá trị luôn. Nhận từ một người gửi đang chờ là lấy giá
  trị của người đó, và nếu có buffer thì giá trị của người gửi vào buffer. Đây
  là luật của runtime, theo đúng thứ tự của nó: ai chờ lâu nhất được trước.
- **Lệnh không hoàn tất được thì bị chặn.** Lời gọi nằm lại trong trạng thái
  với chữ `blocked in a send`, `blocked in a receive` hoặc
  `blocked in select`. Khi một bước khác hoàn tất nó, lời gọi hiện là
  `ready to go on after its send` (hoặc receive). Nó chạy tiếp ở một bước sau,
  `X() resumes [task N]`. Lời gọi bị chặn không bao giờ tự thử lại.
- **`select`** trước hết tính mọi channel và mọi giá trị cần gửi, một lần và
  theo thứ tự trong code. Nếu nhiều case sẵn sàng, phép kiểm thử từng case, vì
  Go chọn ngẫu nhiên. Nếu không case nào sẵn sàng thì `default` chạy. Không có
  `default` thì lời gọi bị chặn trên tất cả các case, và case đầu tiên được
  bước khác hoàn tất sẽ thắng. `select {}` chặn mãi mãi.
- **`close(ch)`** đánh thức mọi người nhận đang bị chặn với giá trị zero và
  `false`, và mọi người gửi đang bị chặn, những người này sẽ panic với
  `send on closed channel`. `for v := range ch` kết thúc khi channel đã đóng và
  rỗng. `defer close(ch)` chạy được.
- **Channel nil** không bao giờ sẵn sàng. `close` một channel nil hay đã đóng,
  và gửi vào channel đã đóng, là lỗi runtime (exit 12, `runtime`).
- **Panic trong goroutine** làm crash cả chương trình, như trong Go. Phép kiểm
  luôn báo nó (`A goroutine panicked`), kể cả khi không có `--strict-panics`.
  Trong action, panic vẫn là từ chối lời gọi. Trong goroutine thì không có
  caller nào để từ chối. Goroutine tự recover panic của nó thì không làm crash
  chương trình.

Channel được in dưới dạng buffer và sức chứa: `chan[1, 2] (cap 2)`, hoặc
`chan[] (cap 0, closed)`. Goroutine được gọi tên bằng lời gọi của nó,
`go worker(1)`, với tham số channel viết là `chan`.

## WaitGroup

`sync.WaitGroup` chạy đúng như package sync chạy nó:

- `wg.Add(n)` và `wg.Done()` thay đổi bộ đếm. Bộ đếm xuống dưới 0 sẽ panic với
  `sync: negative WaitGroup counter`, một lỗi runtime.
- `wg.Wait()` return ngay khi bộ đếm bằng 0. Nếu không, nó chặn lời gọi
  (`blocked in WaitGroup.Wait`). Khi bộ đếm về 0, mọi `Wait` đang bị chặn được
  thả cùng lúc (`ready to go on after its WaitGroup.Wait`). Nếu bộ đếm lại tăng
  trước khi một `Wait` đã được thả kịp return, Go panic với
  `sync: WaitGroup is reused before previous Wait has returned`, và phép kiểm
  cũng vậy.
- `wg.Go(f)` (Go 1.25 trở lên) là `wg.Add(1)` cộng với một goroutine chạy `f`
  rồi gọi `wg.Done()`.
- `&wg`, tham số hay trường `*sync.WaitGroup`, và closure bắt biến `wg` đều chỉ
  cùng một wait group.

`wg.Wait()` chỉ chặn được khi đứng như câu lệnh của một action hay goroutine,
giống thao tác channel.

[wg_add_late.go](../../testdata/models/wg_add_late.go) cho thấy một lỗi hay gặp:
nó gọi `wg.Add(1)` bên trong goroutine, nên `Wait` có thể chạy trước mọi `Add`
và return ngay. [wg_wait.go](../../testdata/models/wg_wait.go) là pool ở đầu trang
này, đã sửa bằng `WaitGroup`.

## Timer

Model dùng timer sẽ có [đồng hồ logic](time.md). Timer theo ngữ nghĩa của Go
1.23 trở lên:

| Go | Điều xảy ra |
| --- | --- |
| `time.After(d)`, `time.NewTimer(d)` | timer chạy một lần, hết hạn lúc now + d |
| `time.NewTicker(d)`, `time.Tick(d)` | ticker cứ mỗi d (`NewTicker` panic khi d <= 0, `Tick` trả nil) |
| `<-t.C`, `<-time.After(d)`, timer trong `select` | sẵn sàng khi đồng hồ tới lúc hết hạn. Giá trị của ticker là nhịp đã đến hạn, và nhịp không ai nhận sẽ bị bỏ |
| `t.Stop()` | true nếu timer chưa được nhận. Không còn giá trị cũ sót lại |
| `t.Reset(d)` | hết hạn lúc now + d, kết quả trả về như `Stop` |
| `ticker.Stop()`, `ticker.Reset(d)` | như trong Go |
| `len(t.C)`, `cap(t.C)` | 0: channel của timer không có buffer |

Timer nổ ở một bước "time passes" cho các lời gọi đang bị chặn trên nó, theo
thứ tự hết hạn. Các timer hết hạn cùng lúc sẽ nổ theo mọi thứ tự. Nhận từ một
timer đã hết hạn thì lấy được giá trị ngay. Giữa hai nhịp đồng hồ, không có gì
nổ.

[chan_timeout.go](../../testdata/models/chan_timeout.go) tìm ra một client bỏ cuộc
sau 2s trong khi server ngủ 3s:

```go
select {
case <-reply:
	outcome = "reply"
case <-time.After(2 * time.Second):
	outcome = "timeout"
}
```

`time.AfterFunc` và package `context` chưa được hỗ trợ. Thay cho `AfterFunc`,
hãy khởi động một goroutine nhận từ `time.After`.

## Fairness

Goroutine không fair trừ khi bạn nói vậy. Một goroutine có thể mãi chưa được
khởi động hoặc mãi ở trạng thái sẵn sàng, và một tính chất về tương lai
(`//tla:eventually`) có thể thất bại vì thế. Đặt `//tla:fair` (hoặc
`//tla:strong_fair`) trên hàm mà goroutine chạy để chúng fair:

```go
//tla:fair
func consume(c chan int) {
	for v := range c {
		got += v
	}
}
```

Goroutine do một action fair khởi động cũng fair như action đó. Các goroutine
khởi động từ cùng một hàm với cùng tham số dùng chung một khoá fairness, như
các lời gọi của một action.

## Lịch chạy

Bước nào đi theo một trong nhiều hướng thì ghi các hướng đã chọn sau chữ
`choosing`. Nhiều case sẵn sàng trong một `select` tạo ra bước như vậy, và các
timer nổ cùng lúc cũng thế:

```text
Replay it: tla-go testdata/models/chan_select.go --replay 'Take() choosing 1'
```

Các số đếm từ 0, theo thứ tự trong code với các case của `select`. Bước trong
lịch cần chọn mà không có `choosing` sẽ dừng với một lỗi cho biết có bao nhiêu
hướng.

## Giới hạn

- `--max-tasks` đếm số lời gọi action đang dở, không đếm goroutine. Goroutine
  chạy vì code của model đã khởi động nó, nên không bao giờ bị cắt. Để số trạng
  thái hữu hạn, hãy giới hạn các action khởi động goroutine bằng
  `//tla:max_calls`.
- **Deadlock** phải tự bật, như với mọi model (`--check-deadlock`). Báo cáo
  deadlock liệt kê từng lời gọi bị chặn cùng số dòng.
- Thao tác channel chỉ chặn được khi đứng như câu lệnh của một action hay
  goroutine:
  - `ch <- v`;
  - `v := <-ch`, `v, ok = <-ch` và `var v = <-ch`;
  - `<-ch` đứng một mình;
  - `select`;
  - `for range ch`.

  Lệnh nhận nằm trong một biểu thức (`n += <-ch`) không được hỗ trợ. Cũng không
  hỗ trợ thao tác channel phải chờ trong hàm phụ, trong `init` hay trong quy
  tắc (những thứ này chạy hết trong một bước), hay lời gọi hàm ở vế trái của
  một lệnh nhận.
- Quy tắc đọc được channel (`len`, `cap`, so sánh với nil) nhưng không gửi,
  nhận hay khởi động goroutine.
- Channel và timer không làm key của map được.
- Chưa có: `sync.Cond`, `context`, `time.AfterFunc`.

## Phép kiểm không làm gì

- **Replay bị bỏ qua.** Không thể lái scheduler của chương trình đã biên dịch
  đi theo trace, nên output ghi `Not replayed on the compiled Go code`. Trình
  thông dịch theo đúng luật của runtime cho channel. Mỗi luật ở đây có một
  model trong `testdata/models/chan_*.go`.
- **`--engine tlc` từ chối** channel, `select` và lệnh `go`, và chỉ ra chỗ đầu
  tiên.
