# Cách hoạt động

Bạn không cần biết TLA+ để dùng tla-go. Trang này giải thích điều gì xảy ra khi
bạn chạy nó, và vì sao có thể tin câu trả lời.

## Từ file của bạn đến câu trả lời

```mermaid
flowchart LR
    M["Your Go model"] --> N["Native engine:<br/>every order of every call"] --> V["Verdict + shortest trace"]
    V --> R["Replay the trace on<br/>the compiled Go code"] --> A{"Same states?"}
    M --> T["Translated to TLA+"] --> C["TLC, the TLA+ checker<br/>(--engine tlc)"] --> X{"Same verdict?"}
    V --> X
    A -->|yes| OK["You get the answer"]
    X -->|yes| OK
    A -->|no| B["tla-go reports its own bug (exit 4)"]
    X -->|no| B
```

1. **tla-go đọc package của bạn** bằng `go/parser` và `go/types` rồi tìm trạng
   thái (biến cấp package), các action (hàm exported không trả kết quả) và các
   quy tắc (hàm exported `func() bool`).
2. **Engine gốc khám phá mọi trạng thái.** Nó bắt đầu từ mỗi trạng thái đầu, thử
   mọi action với mọi tham số từ mọi trạng thái nó tới được, và nhớ mỗi trạng
   thái bằng một fingerprint để không làm lại việc cũ. Lời gọi đang dừng ở
   `tla.Yield` hay mutex là một task, có frame, biến cục bộ và các lệnh `defer`
   riêng, và chạy tiếp nó cũng là một bước. Nó kiểm quy tắc của bạn ở mọi trạng
   thái.
3. **Quy tắc bị phá đầu tiên đi kèm đường ngắn nhất tới đó**, vì phép tìm kiếm
   đi theo chiều rộng: mọi trạng thái cách một bước, rồi mọi trạng thái cách hai
   bước, cứ thế.
4. **Trace được chạy lại trên code đã biên dịch của bạn.** tla-go dựng các file
   của bạn thành một chương trình, thực hiện cùng các lời gọi theo cùng thứ tự
   với goroutine thật được dừng ở `tla.Yield`, và so mọi trạng thái. Trình thông
   dịch được kiểm với trình biên dịch Go ở mọi phản ví dụ.
5. **Với `--engine tlc`, TLC còn kiểm một bản dịch.** tla-go dịch model sang
   TLA+, chạy TLC v1.8.0 trên đó, và đòi hỏi cùng kết luận, cùng quy tắc, cùng số
   trạng thái khác nhau khi qua và cùng độ dài trace khi có vi phạm.

## Trạng thái

Một trạng thái là giá trị của mọi biến cấp package cộng với các lời gọi đang dở.
tla-go ghi nó thành một chuỗi byte chuẩn tắc: các đối tượng được đánh số theo thứ
tự gặp lần đầu, nên việc đối tượng nằm ở đâu trong bộ nhớ không quan trọng, còn
việc những tên nào dùng chung một đối tượng thì có. Slice vẫn dùng chung mảng qua
các bước, và những slice nào chồng lên nhau thì được tính, nhưng capacity dư của
slice không nằm trong chuỗi byte. Fingerprint là FNV-128 của chuỗi byte đó.

Lời gọi không thay đổi gì (không biến nào, không task nào) không phải một bước:
đó là cách một lệnh `return` sớm nói khi nào action được phép chạy, và là lý do
bản dịch cho TLC có `vars' # vars` trong mọi action.

## Liveness

Với tính chất về tương lai, tla-go dựng toàn bộ đồ thị trạng thái, giữ các trạng
thái mà phản ví dụ có thể ở lại, chia chúng thành các thành phần liên thông mạnh
và tìm một thành phần mà mọi action fair đều được tôn trọng (thuật toán chu trình
fair của Emerson và Lei xử lý strong fairness). Phản ví dụ vào thành phần đó bằng
đường ngắn nhất rồi lặp trong đó, hoặc đứng yên. TLC kiểm cùng công thức (`<>P`,
`[]<>P`, `<>[]P`, `P ~> Q`) với `WF_vars`/`SF_vars` trong `Spec`.

## Sao không chỉ viết test?

Một test kiểm một thứ tự lời gọi mà bạn đã nghĩ ra. tla-go kiểm mọi thứ tự, kể cả
những thứ tự bạn sẽ không bao giờ nghĩ tới: hai request chồng lên nhau, một lần
retry sau khi lỗi, một lần ghi tới muộn sau khi dừng.

## Đối chiếu với trình biên dịch

Phản ví dụ được chạy lại trên code đã biên dịch, nhưng model kiểm qua thì không có
trace nào để chạy lại. Vì vậy trình thông dịch còn được fuzz: `TestFuzzAgainstGo`
viết các chương trình Go ngẫu nhiên, chạy chúng cả trong trình thông dịch lẫn bản
đã biên dịch, và so mọi biến sau mỗi bước. Mỗi khác biệt được thu gọn còn vài
dòng. Một lượng nhỏ chạy cùng bộ test. Để chạy nhiều hơn:

```bash
TLA_GO_FUZZ=50 TLA_GO_FUZZ_SEED=1000 go test -run Fuzz -timeout 30m ./internal/replay
```

Các chương trình phủ phần ngôn ngữ tuần tự: số nguyên, số thực, string, struct,
mảng, slice, map, con trỏ, closure, method, interface, generics, `defer`, `recover`, vòng lặp, `switch`, `fmt`,
và lời gọi dừng ở `tla.Yield`. Chúng không phủ channel, goroutine hay package
sync, vì chính Go cũng không cố định thứ tự của những thứ này.

## Giới hạn

- Kiểm qua nghĩa là không có gì sai **với các giá trị và kích thước tla-go đã
  thử** (xem [Viết model](models.md#which-values-tla-go-tries)). Đó không phải
  chứng minh cho mọi input.
- Kiểm qua là nói về model. Khi model là bản sao của code, hãy giữ hai bên khớp
  nhau; khi model chính là code của bạn, nó bao gồm các hàm trong package bạn
  đưa.
- Phần Go mà tla-go không chạy được sẽ làm phép kiểm dừng và chỉ ra dòng; xem
  [Hỗ trợ Go](go-support.md).
