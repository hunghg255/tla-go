# Tìm bug

Trang này là một phương pháp tìm bug thật trong codebase Go bằng tla-go, làm tay
hoặc làm cùng một nhóm coding agent. Các bước đủ đơn giản để một model AI nhỏ làm
theo mà vẫn cho kết quả đáng tin.

## Ý tưởng

Đừng đoán bug nằm ở đâu. Hãy liệt kê mọi hàm. Với mỗi hàm, viết vài quy tắc tổng
quát ("mã hoá rồi giải mã phải ra input ban đầu", "không bao giờ crash trên văn
bản") rồi để tla-go thử mọi input ngắn tạo từ những giá trị hay làm hỏng code.
tla-go in ra input ngắn nhất phá vỡ một quy tắc.

Với code có trạng thái (cache, hàng đợi, máy trạng thái, bất cứ thứ gì có mutex),
hãy mô hình hoá các thao tác thành action và các điểm đan xen bằng `tla.Yield`;
xem [Tính đồng thời](concurrency.md).

## Các lệnh

```bash
go install github.com/hunghg255/tla-go/cmd/tla-go@latest
```

```bash
grep -rnE "^func (\([^)]*\) )?[A-Za-z]" --include=*.go --exclude=*_test.go ./internal > inventory.md
```

```bash
tla-go --max-len 3 checks/<function>/model.go
```

```bash
tla-go --explain checks/<function>/model.go
```

Lệnh đầu cài tla-go, lệnh thứ hai liệt kê mọi hàm, lệnh thứ ba kiểm một model
(`--max-len 3` thử mọi input dài tới 3 giá trị), và lệnh cuối cho biết tla-go đọc
được gì trong model và vì sao có thứ bị bỏ qua.

## Mẫu model

Model chưa import được package của bạn, nên mỗi model chứa một bản sao nguyên văn
của hàm cần kiểm (và các hàm phụ nó gọi), cùng một phần khung gọi hàm với mọi
input ngắn và ghi lại điều đã xảy ra. Replay chạy bản sao chứ không phải bản gốc,
nên hãy copy thật chính xác và ghi lại commit nguồn.

```go
// Slug never crashes, and is idempotent, over every short adversarial input.
// Copied from internal/text/slug.go at commit <sha>.
package model

import "strings"

// ---- the function under check, copied verbatim ----

func Slug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	parts := strings.Fields(strings.ReplaceAll(s, "-", " "))
	return strings.Join(parts, "-")
}

// ---- the harness ----

type Char string

const (
	A     Char = "a"
	Space Char = " "
	Dash  Char = "-"
	Upper Char = "B"
	Tab   Char = "\t"
)

var given, result string
var ran bool

func Run(chars []Char) {
	s := ""
	for _, c := range chars {
		s += string(c)
	}
	given, result, ran = s, Slug(s), true
}

// P3: idempotent.
func Idempotent() bool {
	return !ran || Slug(result) == result
}

// P4: output contract: no leading, trailing or double dash.
func Clean() bool {
	return !ran || !(strings.HasPrefix(result, "-") || strings.HasSuffix(result, "-") || strings.Contains(result, "--"))
}
```

`Run(chars []Char)` với 5 hằng và `--max-len 3` thử mọi string dài tới 3 ký tự:
156 input. Model này qua với 157 trạng thái khác nhau. P1 (không crash) không cần
quy tắc: lỗi runtime của Go luôn làm phép kiểm thất bại, và `--crashes` báo cả
panic của chính hàm đó (khai báo các panic đã ghi trong tài liệu bằng
`//tla:expected ErrX`).

`Run` có thể chạy lại từ mọi trạng thái, nên N input tạo ra N² bước chuyển. Với
vài trăm input thì ổn. Với hàng nghìn, hãy biến input thành một biến trạng thái
`//tla:any` (`//tla:any` rồi `var chars []Char`, và quy tắc tính kết quả từ đó).
Khi ấy mỗi input là một trạng thái đầu và không gì phải chạy hai lần: 19608 chuỗi
version mất một giây thay vì hàng giờ ([real-code.md](real-code.md)).

### Input đáng thử

| Loại | Giá trị |
| --- | --- |
| String | Nối một slice của kiểu string có tên với khoảng 5 hằng. Dùng nhiều model cho bảng chữ cái lớn hơn. Luôn hữu ích: `" "`, `"\t"`, `"\n"`, `"\\"`, `"/"`, `"."`, `"%"`, `"'"`, `"\""`, `"é"`, `"\ufeff"`, `"\x00"` |
| Cú pháp | Thêm các ký tự mà hàm xử lý đặc biệt. Markdown: `` * _ ` [ ] ``. HTML: `< > & "`. URL: `/ ? # % & =`. Cron: `* / , -`. JSON: `{ } " \` |
| Int | `//tla:values n -1, 0, 1, 2, 59, 60, 99, 100, 1000, 1024, 1<<31, 1<<53` và các cận của kiểu (`math.MaxInt32` viết thành hằng) |
| Record | Tham số struct: tla-go tạo mọi tổ hợp các trường. Cho mỗi trường một kiểu có tên với các hằng để giữ nó nhỏ |
| Hai user | Giữ hai id user dưới dạng hằng của một kiểu có tên để kiểm phân quyền |

## Các tính chất cần kiểm

Tính chất ở đây là quy tắc tổng quát hợp với nhiều hàm. Hãy áp dụng mọi cái phù
hợp.

| | Tính chất | Áp dụng cho | Quy tắc |
| --- | --- | --- | --- |
| P1 | Không crash | mọi thứ | không có lỗi runtime; chỉ có panic hay lỗi đã ghi trong tài liệu |
| P2 | Đi rồi về | Marshal/Unmarshal, Encode/Decode, Format/Parse, String/Parse | `back(forth(x)) == x` |
| P3 | Luỹ đẳng | Normalize, Clean, Trim, Sanitize, Canonicalize, Truncate | `f(f(x)) == f(x)` |
| P4 | Cam kết output | mọi thứ có kết quả được ghi trong tài liệu hoặc có kiểu | điều kiện đã nêu: độ dài tối đa, ký tự cho phép, đã sắp xếp, không trùng, cú pháp hợp lệ, `err != nil` đúng khi tài liệu nói vậy |
| P5 | Khớp nhau | hai cách cài đặt của cùng một thứ: đường nhanh và đường chậm, cũ và mới, hai bản của một quy tắc | `a(x) == b(x)` |
| P6 | Thứ tự | giới hạn, bậc, giá, độ ưu tiên, ngày | input lớn hơn không bao giờ cho kết quả nhỏ hơn ở nơi không nên |
| P7 | Xử lý mọi trường hợp | mọi `switch` trên enum, status, role hay kind | mỗi hằng nhận câu trả lời có chủ đích (không rơi âm thầm vào `default`) |
| P8 | Máy trạng thái | các trường status | chỉ có các chuyển đổi được phép; không gì rời khỏi trạng thái cuối |
| P9 | Phân quyền | mọi thứ nhận một user rồi trả về hay đổi dữ liệu | user B không bao giờ đọc hay đổi dữ liệu của user A |
| P10 | Escape | mọi thứ dựng HTML, SQL, URL, shell, Markdown hay prompt | văn bản của người dùng trở lại đúng là văn bản, không bao giờ thành markup |
| P11 | Thời gian | ngày, khoảng thời gian, lặp lại, cron | cuối tháng, ngày nhuận và đổi múi giờ đều đúng (mô hình hoá ngày bằng int) |
| P12 | Tiền | giá, tín dụng, số đếm, phần trăm | tổng chính xác; không dưới 0 hay vượt trần; số hiển thị bằng số thu |
| P13 | Thuần khiết | mọi thứ trông như hàm thuần | gọi hai lần ra cùng kết quả; slice hay map đầu vào không bị đổi |
| P14 | Đồng thời | mọi thứ lấy mutex, hoặc đọc rồi ghi trạng thái dùng chung | invariant đúng trong mọi cách đan xen (`tla.Yield` ở nơi code thật có thể bị ngắt) |

## Thứ tự làm việc

1. Liệt kê mọi hàm trong thư mục bạn đang quét.
2. Với mỗi hàm, ghi ra tính chất nào áp dụng được. Hàm chỉ gọi database hay API
   thì ghi "skip: I/O only".
3. Viết một model có quy tắc cho mọi tính chất áp dụng được, rồi chạy nó.
4. Kiểm qua với ít hơn khoảng 20 trạng thái khác nhau thì chứng minh được rất ít.
   Hãy mở rộng input.
5. Cứ 10 hàm, cố tình phá một quy tắc (`return false`) và xác nhận tla-go báo lỗi.
   Cách dựng không thể thất bại thì không chứng minh gì.
6. Dành nhiều nhất 15 phút cho một hàm, rồi đi tiếp và ghi lại vì sao bạn dừng.

## Khi nào một quy tắc bị phá là bug thật

Quy tắc bị phá chỉ tính là bug khi đủ cả sáu điều sau:

1. Output của tla-go cho thấy input và kết quả sai, và dòng replay nói code đã
   biên dịch tới cùng trạng thái.
2. Gọi hàm gốc (không phải bản sao) với input đó, trong một test Go, cho cùng kết
   quả sai.
3. Có thứ nói rõ hành vi đúng: doc comment, test, trang tài liệu, spec hay RFC,
   kiểu dữ liệu, hoặc hàm ngược của chính nó. Hãy trích dẫn.
4. Một caller thật có thể truyền input đó, qua văn bản người dùng, API, dữ liệu đã
   lưu hay service khác.
5. Chưa ai báo bug này: hãy tìm trong issue và changelog.
6. Một bản sửa nhỏ làm chính model đó qua (`tla-go model.go --replay
   '<schedule>'` qua, rồi đến toàn bộ phép kiểm).

Nếu không, hãy ghi nó là bị loại, kèm lý do. Không tìm được bug nào là kết quả
hợp lệ; một báo cáo yếu thì không.

## Cách viết báo cáo bug

Mỗi bug một trang, theo thứ tự:

1. **Bug**: người dùng làm gì và nhận được gì, cùng version hay commit bạn đã kiểm.
2. **Model**: file model, nguyên văn.
3. **tla-go tìm thấy gì**: output của tla-go, nguyên văn, có dòng `Replay it`.
4. **Một test Go** tái hiện bug trên code gốc.
5. **Cách sửa**: bản vá và kích thước của nó (`+N −M`). Sau khi sửa, chính model đó
   không còn vi phạm.

## Quét bằng nhiều agent

Chia việc theo thư mục: mỗi agent một thư mục, và không bao giờ hai agent cùng một
thư mục. Đưa cho mỗi agent prompt trong
[Coding agent](coding-agents.md#scan-a-folder-for-bugs), chỉ đổi thư mục và tên của
nó. Mỗi agent làm trong checkout riêng, nên bản sửa tạm nó thử không đụng tới file
của ai. Khi mọi agent xong, gộp các file `findings/*.md` và bỏ phần trùng.
