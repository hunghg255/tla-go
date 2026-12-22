# Bắt đầu nhanh

Kiểm model Go đầu tiên của bạn trong năm phút. Muốn thử mà chưa cần cài gì,
hãy mở [playground](https://hunghg255.github.io/tla-go/vi/playground.html):
nó chạy bộ kiểm ngay trong trình duyệt.

## Cài đặt

```bash
go install github.com/hunghg255/tla-go/cmd/tla-go@latest
```

tla-go cần Go 1.22 trở lên. Engine mặc định không cần gì thêm.
`--engine tlc` cần Java 11 trở lên trong `PATH`; tla-go tự tải file jar TLC
đúng phiên bản ở lần dùng đầu.

## Một model có bug

Tạo một thư mục cho model và thêm package `tla` vào module của nó:

```bash
mkdir -p model && cd model && go mod init example.com/model && go get github.com/hunghg255/tla-go/tla
```

Viết `tickets.go`: hai người cùng lúc mua tấm vé cuối cùng.

```go
package tickets

import "github.com/hunghg255/tla-go/tla"

var tickets = 1
var sold = 0

func Buy() {
	if tickets > 0 {
		tla.Yield() // waiting for the payment: another Buy can run here
		tickets--
		sold++
	}
}

func NeverOversold() bool {
	return sold <= 1
}
```

- `tickets` và `sold` là **trạng thái** (state).
- `Buy` là một **action**: tla-go gọi nó theo mọi thứ tự, tối đa hai lời gọi
  cùng lúc, và cho mỗi lời gọi tạm dừng tại `tla.Yield()`.
- `NeverOversold` là một **quy tắc** (rule): nó phải đúng ở mọi trạng thái.

## Chạy thử

```bash
tla-go tickets.go
```

```text
Checking tickets.go: 2 state variables, 1 actions, 1 invariants and checks, 0 properties, 1 initial states.
Error: Invariant NeverOversold is violated.
Error: The behavior up to this point is:
State 1: <Initial predicate>
  tickets = 1
  sold = 0

State 2: <Buy() [task 1]>
  tickets = 1
  sold = 0
  (Buy() [task 1] paused at line 10)

State 3: <Buy() [task 2]>
  tickets = 1
  sold = 0
  (Buy() [task 1] paused at line 10)
  (Buy() [task 2] paused at line 10)

State 4: <Buy() resumes [task 1]>
  tickets = 0
  sold = 1
  (Buy() [task 2] paused at line 10)

State 5: <Buy() resumes [task 2]>
  tickets = -1
  sold = 2
...
Replay it: tla-go tickets.go --replay 'Buy(); Buy(); resume 1; resume 2'
Replayed on the compiled Go code: it reaches the same states.
```

Cả hai người mua đều thấy còn một vé trước khi có ai trả tiền. Dòng cuối cho
biết đúng các bước đó, khi chạy bằng Go thật với goroutine thật, cũng tới
cùng những trạng thái này. Exit code là 12.

## Sửa bug

Kiểm tra lại sau khi tạm dừng:

```go
func Buy() {
	if tickets > 0 {
		tla.Yield()
		if tickets == 0 {
			return // sold out while we waited
		}
		tickets--
		sold++
	}
}
```

```bash
tla-go tickets.go --replay 'Buy(); Buy(); resume 1; resume 2'
```

Lịch chạy cũ giờ chạy đến hết mà không có lỗi: người mua thứ hai return sau
khi tạm dừng. Sau đó chạy lại toàn bộ phép kiểm bằng `tla-go tickets.go`,
nó cũng qua.

## Đọc tiếp

- [Viết model](models.md): trạng thái, action, quy tắc, giá trị, directive
- [Tính chất](properties.md): "rồi sẽ xảy ra", fairness, quy tắc cho từng
  bước
- [Tính đồng thời và code thật](concurrency.md): `tla.Yield`, mutex, chạy
  lại trace
- [Tham khảo CLI](cli.md), [Go API](api.md),
  [Coding agent](coding-agents.md)
