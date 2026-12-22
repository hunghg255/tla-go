# Thời gian logic

Code có đọc đồng hồ (lease, timeout, circuit breaker, rate limiter) có thể được
kiểm nguyên như đã viết: `time.Now()`, `t.Before(u)`, `t.Add(d)`, `time.Since`,
`time.Sleep`. Model gọi `time.Now`, `Since`, `Until` hay `Sleep` sẽ có một đồng
hồ logic trong trạng thái. Đồng hồ chỉ chạy khi tla-go cho nó chạy, nên một
deadline trôi qua vào lúc bộ kiểm chọn, và nó thử thời điểm đó ở giữa mọi cặp
bước.

```go
package lease

import "time"

type Owner string

const (
	A Owner = "a"
	B Owner = "b"
)

var holder Owner
var expires time.Time
var writes []Owner

func Acquire(o Owner) {
	now := time.Now()
	if holder == "" || !now.Before(expires) {
		holder, expires = o, now.Add(2*time.Second)
	}
}

// Checks the lease, sleeps, then writes without checking again.
//
//tla:max_calls 1
func Work(o Owner) {
	if holder != o || time.Until(expires) <= 0 {
		return
	}
	time.Sleep(1500 * time.Millisecond)
	writes = append(writes, o)
}

// Every write is by the holder of a live lease.
func WritesHoldTheLease() bool {
	return len(writes) == 0 || (writes[len(writes)-1] == holder && time.Now().Before(expires))
}
```

```text
$ tla-go --clock-step 500ms --max-clock-steps 6 lease.go
Checking lease.go: 3 state variables, 2 actions, 1 invariants and checks, 0 properties, 1 initial states.
The clock starts at 2026-01-01T00:00:00Z (start); time passes in steps of 500ms, at most 6 times (--clock-step, --max-clock-steps).
Error: Invariant WritesHoldTheLease is violated.
...
State 6: <time passes to start+1.5s>
  holder = "a"
  expires = start+2s
  writes = nil
  time = start+1.5s
  (Work("a") [task 1] in time.Sleep until start+1.5s, at line 30)
  (Work() started 1 of 1 times)

State 7: <Work("a") resumes [task 1]>
...
Replay it: tla-go lease.go --replay 'Acquire("a"); Work("a"); tick; tick; tick; resume 1; tick'
Replayed on the compiled Go code: it reaches the same states.
```

## Đồng hồ chạy thế nào

- Đồng hồ bắt đầu ở 2026-01-01 00:00 UTC (như trong tla-py). Trace hiện thời
  gian theo khoảng cách từ mốc đó (`start+1.5s`), thời gian zero là
  `time.Time{}`, và bản thân đồng hồ là `time = ...` trong mỗi trạng thái.
- Code chạy không tốn thời gian. Thời gian chỉ trôi trong một bước **time
  passes**, đẩy đồng hồ đi `--clock-step` (mặc định 1s). Nó có thể xảy ra ở mọi
  trạng thái, giữa mọi cặp bước, và cả khi có lời gọi đang dừng ở `tla.Yield`.
- Thời gian trôi nhiều nhất `--max-clock-steps` lần trong một chuỗi hành vi
  (mặc định 3; 0: không bao giờ), nên số trạng thái là hữu hạn. Kết quả qua chỉ
  đúng cho chừng đó thời gian: hãy chọn bước và số lần đủ vượt qua timeout dài
  nhất của model. Khoảng thời gian là bội số của bước sẽ thấy được cả hai phía
  của mọi deadline: bước đúng deadline và bước sau đó.
- `time.Sleep(d)` trong thân của action tạm dừng lời gọi, như `tla.Yield`, và
  lời gọi có thể chạy tiếp khi đồng hồ tới giờ thức. Với `d <= 0`, nó return
  ngay, như trong Go. Giấc ngủ dài hơn mức đồng hồ có thể tới sẽ không bao giờ
  hết: với `--check-deadlock` đó là một deadlock, và output nói rằng có thể đó
  chỉ là giới hạn của đồng hồ.
- **Thời gian trôi không fair** trừ khi bạn nói vậy. Không có nó, một chuỗi
  hành vi có thể đứng mãi ở một thời điểm, nên các tính chất
  `//tla:eventually` chờ một deadline sẽ thất bại. `--fair-clock` làm việc thời
  gian trôi trở nên weakly fair: chuỗi hành vi không dừng khi thời gian còn trôi
  được. Giới hạn vẫn giữ: sau `--max-clock-steps` bước, thời gian dừng hẳn.
- Quy tắc được đọc đồng hồ: `time.Now()` trong quy tắc là thời gian của trạng
  thái, còn `tla.Old(time.Now())` trong quy tắc `//tla:always` là thời gian
  trước bước đó.

## Những gì chạy trên đồng hồ

| Hàm | |
| --- | --- |
| `time.Now`, `time.Since`, `time.Until` | đồng hồ logic |
| `time.Sleep` | dừng cho đến khi đồng hồ tới giờ thức (chỉ khi là câu lệnh của chính action) |
| Method của `Time` | `Add`, `Sub`, `Before`, `After`, `Equal`, `Compare`, `IsZero`, `Unix`, `UnixMilli`, `UnixNano`, `Truncate`, `Round`, `String` |
| Method của `Duration` | `Seconds`, `Minutes`, `Hours`, `Milliseconds`, `Microseconds`, `Nanoseconds`, `String`, `Truncate`, `Round`, `Abs` |
| Giá trị | `time.Time` trong biến, trường, slice và map; `time.Duration` và các hằng của nó (`time.Second`) |

Các method là của chính package time, chạy trên thời gian của đồng hồ, nên cho
kết quả đúng như code đã biên dịch. `Duration` là số nguyên nano giây và được
in như vậy (`2000000000`).

Timer (`time.After`, `NewTimer`, `NewTicker`, `Tick`, `Stop`, `Reset`) chạy
trên cùng đồng hồ: xem [Timer](channels.md#timers).

Chưa có: `time.AfterFunc`, `context.WithTimeout`, `time.Unix` và `time.Date`
(chúng phụ thuộc múi giờ địa phương), `AddDate`, `Format` và `Parse`, `Local`
và `In`. Mỗi cái đều làm phép kiểm dừng và chỉ ra dòng. Bộ dịch TLA+ nhận
duration, vốn là int, nhưng không nhận đồng hồ hay `time.Time`: `--engine tlc`
chỉ ra chỗ dùng đầu tiên.

## Replay

Replay chạy code đã biên dịch trên cùng đồng hồ. Trong bản sao model của nó, các
lời gọi `time.Now`, `Since`, `Until` và `Sleep` đi tới một đồng hồ bắt đầu ở
cùng thời điểm và chạy ở nơi trace cho thời gian trôi; `Sleep` dừng goroutine
cho đến khi trace cho lời gọi chạy tiếp. Mọi thứ khác là package time thật.
Trong một lịch chạy, `tick` là một bước time passes:

```bash
tla-go lease.go --clock-step 500ms --max-clock-steps 6 --replay 'Acquire("a"); Work("a"); tick; tick; tick; resume 1'
```

[real_gobreaker.go](../../testdata/models/real_gobreaker.go) kiểm
`github.com/sony/gobreaker` được copy nguyên văn, kể cả `time.Now`.
