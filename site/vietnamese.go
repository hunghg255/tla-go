package main

import "fmt"

// tr returns the site's text s in a language. Text without a translation
// fails the build, so the Vietnamese site has no English left in it by
// accident.
func tr(lang, s string) (string, error) {
	if lang == "en" {
		return s, nil
	}
	if v, ok := vietnamese[s]; ok {
		return v, nil
	}
	return "", fmt.Errorf("vietnamese.go has no translation of %q", s)
}

// vietnamese holds the site's own text: the landing page, the frame around
// the documents, and the playground. The documents are in docs/vi.
var vietnamese = map[string]string{
	// the frame
	"Docs":                   "Tài liệu",
	"Playground":             "Playground",
	"Site":                   "Trang web",
	"Documentation":          "Tài liệu",
	"Start":                  "Bắt đầu",
	"Reference":              "Tham khảo",
	"In practice":            "Thực hành",
	"Pages":                  "Các trang",
	"Previous":               "Trước",
	"Next":                   "Tiếp",
	"On this page":           "Trong trang này",
	"This page as Markdown":  "Trang này dạng Markdown",
	"Edit it on GitHub":      "Sửa trên GitHub",
	"Source on GitHub":       "Mã nguồn trên GitHub",
	"Copy":                   "Copy",
	"Copy the command":       "Copy lệnh",
	"Open in the playground": "Mở trong playground",
	`tla-go is the Go counterpart of <a href="https://github.com/theexperiencecompany/tla-py">tla-py</a> and <a href="https://github.com/aidenybai/tla-ts">tla-ts</a>, and cross-checks its verdicts with <a href="https://github.com/tlaplus/tlaplus">TLC</a>.`: `tla-go là phiên bản cho Go của <a href="https://github.com/theexperiencecompany/tla-py">tla-py</a> và <a href="https://github.com/aidenybai/tla-ts">tla-ts</a>, và đối chiếu kết luận của nó với <a href="https://github.com/tlaplus/tlaplus">TLC</a>.`,

	// the landing page
	"tla-go: model-check your Go code": "tla-go: model-check code Go của bạn",
	"tla-go model-checks plain Go: every call, every argument, every interleaving. When a rule breaks it prints the shortest trace and replays it on the compiled code.": "tla-go model-check code Go bình thường: mọi lời gọi, mọi tham số, mọi cách đan xen. Khi một quy tắc bị phá, nó in trace ngắn nhất rồi chạy lại trên code đã biên dịch.",
	"Find the interleaving that breaks your Go code.": "Tìm ra thứ tự chạy làm hỏng code Go của bạn.",
	"tla-go runs a plain Go file under a model checker. It calls every exported function with every argument, in every order, pauses calls where another may run, and checks your rules in every state. When a rule breaks, you get the shortest trace, and that trace runs again on the compiled code.": "tla-go chạy một file Go bình thường dưới một model checker. Nó gọi mọi hàm exported với mọi tham số, theo mọi thứ tự, dừng lời gọi ở nơi lời gọi khác có thể chen vào, và kiểm quy tắc của bạn ở mọi trạng thái. Khi một quy tắc bị phá, bạn nhận được trace ngắn nhất, và trace đó được chạy lại trên code đã biên dịch.",
	"Try it in the playground":         "Thử trong playground",
	"Read the quickstart":              "Đọc hướng dẫn nhanh",
	"A check that finds a lost update": "Một phép kiểm tìm ra cập nhật bị mất",
	"two increments, but count is 1.":  "tăng hai lần nhưng count chỉ là 1.",
	"How a check runs":                 "Một phép kiểm chạy thế nào",
	"You write a model in Go":          "Bạn viết model bằng Go",
	"Package variables are the state, exported functions are the actions, and an exported <code>func() bool</code> is a rule. <code>tla.Yield()</code> marks where another call may run in between.": "Biến cấp package là trạng thái, hàm exported là action, và một hàm exported <code>func() bool</code> là quy tắc. <code>tla.Yield()</code> đánh dấu nơi lời gọi khác có thể chen vào giữa.",
	"tla-go explores every state": "tla-go khám phá mọi trạng thái",
	"The search is breadth-first, so the trace it prints is the shortest one. Properties about the future are checked with fairness. With <code>--engine tlc</code>, TLC checks the same model and must agree.": "Phép tìm kiếm đi theo chiều rộng nên trace in ra là ngắn nhất. Tính chất về tương lai được kiểm cùng fairness. Với <code>--engine tlc</code>, TLC kiểm cùng model đó và phải cho cùng kết luận.",
	"The trace runs on the compiled code": "Trace chạy trên code đã biên dịch",
	"tla-go builds your model with the Go compiler, replays the trace, and compares every state. After a fix, <code>--replay</code> runs the same schedule again.": "tla-go dựng model bằng trình biên dịch Go, chạy lại trace và so từng trạng thái. Sau khi sửa, <code>--replay</code> chạy lại đúng lịch đó.",
	"Go, as the compiler runs it": "Go, đúng như trình biên dịch chạy",
	"Exact semantics":             "Ngữ nghĩa chính xác",
	"Integers wrap, maps and slices alias, closures capture by reference, and <code>slices.SortFunc</code> runs Go's own sort. Go it cannot run stops the check and names the line.": "Số nguyên tràn vòng, map và slice dùng chung dữ liệu, closure bắt biến theo tham chiếu, và <code>slices.SortFunc</code> chạy chính sort của Go. Phần Go nó không chạy được sẽ làm phép kiểm dừng và chỉ ra dòng.",
	"Concurrency": "Tính đồng thời",
	"Calls pause at <code>tla.Yield</code> and block on locks, channels and wait groups, with up to <code>--max-tasks</code> in flight.": "Lời gọi dừng ở <code>tla.Yield</code> và bị chặn trên khoá, channel và wait group, với tối đa <code>--max-tasks</code> lời gọi đang dở.",
	"Logical time": "Thời gian logic",
	"<code>time.Now</code>, <code>time.Sleep</code> and deadlines run on a clock the checker moves between any two steps.": "<code>time.Now</code>, <code>time.Sleep</code> và deadline chạy trên một đồng hồ mà bộ kiểm cho chạy ở giữa mọi cặp bước.",
	"Crashes are bugs": "Crash là bug",
	"An index out of range or a nil map write fails the check. <code>--crashes</code> also reports the panics your own code raises.":                                                                                 "Chỉ số ngoài phạm vi hay ghi vào map nil làm phép kiểm thất bại. <code>--crashes</code> báo cả panic do chính code của bạn gây ra.",
	`Checked on published code: <code>path.Clean</code>, <code>x/mod/semver</code>, and <code>sony/gobreaker</code> copied verbatim. <a href="docs/real-code.html">See the models and the bugs planted in them</a>.`: `Đã kiểm trên code đã phát hành: <code>path.Clean</code>, <code>x/mod/semver</code>, và <code>sony/gobreaker</code> copy nguyên văn. <a href="docs/real-code.html">Xem các model và những bug được cài vào đó</a>.`,

	// the playground
	"Write a Go model and check it in the browser: the shortest trace to a bug, the state graph and the TLA+ translation.": "Viết một model Go và kiểm nó ngay trong trình duyệt: trace ngắn nhất tới bug, đồ thị trạng thái và bản dịch TLA+.",
	"Example":                "Ví dụ",
	"Options":                "Tuỳ chọn",
	"Calls in flight":        "Số lời gọi cùng lúc",
	"Most states":            "Số trạng thái tối đa",
	"Report deadlocks":       "Báo deadlock",
	"Report every panic":     "Báo mọi panic",
	"Copy link":              "Copy link",
	"Check":                  "Kiểm",
	"Model":                  "Model",
	"Go source of the model": "Mã Go của model",
	"Tab indents. Press Escape, then Tab, to leave the editor.": "Tab để thụt lề. Nhấn Escape rồi Tab để rời khung soạn thảo.",
	"Result":                        "Kết quả",
	"Trace":                         "Trace",
	"States":                        "Trạng thái",
	"TLA+":                          "TLA+",
	"Output":                        "Output",
	"Loading the checker…":          "Đang tải bộ kiểm…",
	"Zoom out":                      "Thu nhỏ",
	"Zoom in":                       "Phóng to",
	"Fit":                           "Vừa khung",
	"The checker did not load: {0}": "Không tải được bộ kiểm: {0}",
	"Ready. Check the model with Ctrl Enter.": "Sẵn sàng. Nhấn Ctrl Enter để kiểm model.",
	"The checker stopped: {0}.":               "Bộ kiểm đã dừng: {0}.",
	"it could not be loaded":                  "không tải được",
	"Checking…":                               "Đang kiểm…",
	"Checking… {0} s":                         "Đang kiểm… {0} s",
	"Stop":                                    "Dừng",
	"Stopped.":                                "Đã dừng.",
	"The model does not load.":                "Không đọc được model.",
	"Fix the model first.":                    "Hãy sửa model trước.",
	"1 state":                                 "1 trạng thái",
	"{0} states":                              "{0} trạng thái",
	"No error in {0}.":                        "Không có lỗi trong {0}.",
	"tla-go can't run this model: {0}":        "tla-go không chạy được model này: {0}",
	"This model has no TLA+ translation: {0}. The check above does not need one.": "Model này không dịch được sang TLA+: {0}. Phép kiểm ở trên không cần bản dịch.",
	"unknown": "không rõ",
	"Every rule holds in all {0}, at most {1} steps from the start.": "Mọi quy tắc đều đúng trong cả {0}, cách trạng thái đầu nhiều nhất {1} bước.",
	"State {0}": "Trạng thái {0}",
	"The start": "Bắt đầu",
	"Copied":    "Đã copy",
	"The browser has no Go compiler. To run this trace on the compiled code:": "Trình duyệt không có trình biên dịch Go. Để chạy trace này trên code đã biên dịch:",
	"{0} are too many to draw; the limit is 80.":                              "{0} là quá nhiều để vẽ; giới hạn là 80.",
	"There is no state to draw.":                                              "Không có trạng thái nào để vẽ.",
	"and {0} more":                                                            "và {0} dòng nữa",
	"{0} and {1} more":                                                        "{0} và {1} lời gọi nữa",
	"{0} states and {1} steps between them":                                   "{0} trạng thái và {1} bước giữa chúng",
	"{0} fails.":                                                              "{0} bị lỗi.",
	"Nothing more happens, ever.":                                             "Từ đây không còn gì xảy ra nữa.",
	"{0} goes back to state {1}, and this repeats forever.":                   "{0} quay lại trạng thái {1}, và cứ thế lặp mãi.",
	"Link copied":                                                             "Đã copy link",
	"Link in the address bar":                                                 "Link ở thanh địa chỉ",
	"The link's model could not be read; this is an example.":                 "Không đọc được model trong link; đây là một ví dụ.",
	"A lost update":                                                           "Cập nhật bị mất",
	"The same, with a mutex":                                                  "Như trên, có mutex",
	"A lock that is copied":                                                   "Khoá bị copy",
	"A negative transfer":                                                     "Chuyển số tiền âm",
	"Two buyers, one ticket":                                                  "Hai người mua, một vé",
	"A worker pool":                                                           "Worker pool",
	"A lease that expires":                                                    "Lease hết hạn",
	"A job that never finishes":                                               "Job không bao giờ xong",
	"A server that flaps":                                                     "Server chập chờn",
}
