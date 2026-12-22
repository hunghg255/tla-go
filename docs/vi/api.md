# Go API

Dùng API để chạy tla-go từ công cụ và test của bạn: kiểm một model, chạy một
lịch, hoặc dịch model sang TLA+, rồi đọc kết quả dưới dạng giá trị Go thay vì
văn bản.

```bash
go get github.com/hunghg255/tla-go
```

## Một test có kiểm model

```go
package bank_test

import (
	"testing"

	tlago "github.com/hunghg255/tla-go"
)

func TestBankModel(t *testing.T) {
	res, err := tlago.Check([]string{"model/bank.go"}, tlago.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != tlago.Pass {
		for _, step := range res.Trace {
			t.Log(step.Label, step.State)
		}
		t.Fatalf("%s: %s\nreplay: tla-go model/bank.go --replay '%s'", res.Status, res.Message, res.Schedule)
	}
}
```

Model là một package riêng (nó có trạng thái cấp package của riêng nó), nên hãy
để nó trong thư mục riêng, chẳng hạn `model/`, và đưa đường dẫn tới đó.

## `Check`

`Check(paths []string, opts Options) (*Result, error)` kiểm model trong `paths`
(các file Go của một package, hoặc một thư mục) bằng engine gốc. Error dành cho
model không load được hoặc sai kiểu; model dùng phần Go mà tla-go không chạy được
sẽ cho một `Result` với status `unsupported`.

`Check` không chạy TLC và không chạy lại trên code đã biên dịch; dòng lệnh làm cả
hai việc đó (`--engine tlc`, và replay sau mỗi vi phạm).

| Trường của `Options` | Ý nghĩa |
| --- | --- |
| `MaxStates` | Dừng sau chừng này trạng thái khác nhau (mặc định 1.000.000) |
| `MaxTasks` | Số lời gọi đang dở cùng lúc (mặc định 2) |
| `MaxLen` | Slice hay map dài nhất được thử (mặc định 2) |
| `IntMin`, `IntMax` | Các int được thử (mặc định -3..3; 0..0 nghĩa là mặc định) |
| `Strings` | Các string được thử (mặc định `""`, `"a"`, `"b"`) |
| `CheckDeadlock` | Thất bại ở trạng thái mà không action nào thay đổi được gì |
| `StrictPanics` | Thất bại khi model tự panic |
| `Expect` | Các biến lỗi mà panic được mang theo mà không thất bại, đi cùng `StrictPanics` |
| `ClockStep` | Một bước "time passes" đẩy đồng hồ đi bao xa (mặc định 1s; xem [Thời gian logic](time.md)) |
| `MaxClockSteps` | Thời gian được trôi bao nhiêu lần trong một chuỗi hành vi (0 là mặc định, 3; dưới 0 là không bao giờ) |
| `FairClock` | Thời gian trôi là weakly fair, dùng cho các tính chất |

| Trường của `Result` | Nội dung |
| --- | --- |
| `Status` | `pass`, `invariant-violation`, `step-rule-violation`, `runtime-error`, `panic`, `deadlock`, `property-violation`, `max-states` hoặc `unsupported` |
| `Rule` | Quy tắc hay tính chất bị phá |
| `Message` | Dòng đầu tiên mà dòng lệnh in ra |
| `Trace` | Các bước, từ trạng thái đầu |
| `LoopTo`, `Stutter` | Với tính chất: trạng thái mà trace quay lại (đếm từ 1), hoặc trace kết thúc bằng việc không làm gì mãi mãi |
| `Failed` | Lời gọi đã crash sau trace, nếu có |
| `Schedule` | Trace dưới dạng lịch cho `Run` và `--replay` |
| `ExitCode` | Exit code của dòng lệnh cho kết luận này |
| `Generated`, `Distinct`, `Depth` | Các số đếm của phép tìm kiếm |

Mỗi `Step` có `Action` dẫn tới nó (`""` với trạng thái đầu), `Label` mà trace in
ra, `State` (giá trị từng biến, định dạng như trace in), `Tasks` đang dở và, với
model có đọc đồng hồ, `Time` của nó (`start+2s`). Bước mà thời gian trôi có
`Action` là `""` và `Label` dạng `time passes to start+2s`.

## `Run`

`Run(paths []string, schedule string, opts Options) (*Result, error)` chạy một
lịch, kiểm quy tắc sau mỗi bước, rồi chạy cùng các lời gọi đó trên code Go đã
biên dịch khi máy có lệnh `go`. Nó trả error nếu lịch không hợp với model (action
không tồn tại), hoặc nếu code đã biên dịch không tới cùng các trạng thái.

```go
res, err := tlago.Run([]string{"model/counter.go"}, "Increment(); Increment(); resume 1; resume 2", tlago.Options{})
```

## `TLA`

`TLA(paths []string, opts Options) (module, config string, err error)` trả về
module TLA+ (`TlaGoModel`) và cấu hình TLC mà dòng lệnh kiểm với `--engine tlc`.
Error chỉ ra dòng mà bộ dịch không nhận.
