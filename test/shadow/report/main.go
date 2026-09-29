// Command report đọc test/shadow/results.jsonl (shadowproxy ghi, mỗi cặp
// Nest/Go một dòng) và in bảng Markdown theo rule: tổng, match, diff,
// diff_volatile, skip_429, skip_304, skip_nest_error, skip_sample, go_error —
// spec §6.3, §12.B — rồi match_2xx và số dòng theo nhóm status Nest (spec
// §11.5). skip_nest_error (leg Nest lỗi, không mirror) và skip_sample (trường
// sample của rule không chọn request, không mirror) hiện riêng, không tính vào
// ngưỡng: -min và -min-2xx so với số match, tức số cặp đã mirror.
//
//	go run ./test/shadow/report -since 2026-09-20T03:00:00Z \
//	    -require "GET /api/v1/shops/{id}" -min 200 -min-2xx 150 -mau-volatile 10
//
// -mau-volatile N in thêm N dòng diff_volatile mẫu và các đường volatile gặp
// nhiều nhất, để soát tay và dán vào PR cắt route (S12).
//
// Exit 0: đạt (hoặc không có -require). Exit 1: một rule trong -require có
// match < -min, match có status Nest 2xx < -min-2xx, hoặc diff + go_error > 0.
// Exit 2: dùng sai cờ hoặc không đọc được đầu vào.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// danhSach là cờ lặp được: mỗi lần -require thêm một rule.
type danhSach []string

func (d *danhSach) String() string     { return strings.Join(*d, ", ") }
func (d *danhSach) Set(v string) error { *d = append(*d, v); return nil }

// run parse cờ, mở file rồi giao cho tally/render/check; trả exit code.
func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("report", flag.ContinueOnError)
	fs.SetOutput(stderr)
	in := fs.String("in", "test/shadow/results.jsonl", "file kết quả của shadowproxy")
	sinceStr := fs.String("since", "", "chỉ đếm dòng có ts >= mốc này (RFC3339), để đếm riêng một phiên")
	var require danhSach
	fs.Var(&require, "require", `rule bắt buộc đạt ngưỡng, đúng mẫu trong routes.yaml (lặp được), vd "GET /api/v1/categories/tree"`)
	min := fs.Int("min", 200, "số match tối thiểu cho mỗi rule trong -require")
	min2xx := fs.Int("min-2xx", 0, "số match tối thiểu có status Nest 2xx cho mỗi rule trong -require (0 = tắt)")
	soMau := fs.Int("mau-volatile", 0, "in N dòng diff_volatile mẫu và các đường volatile gặp nhiều nhất (0 = không in)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "đối số thừa: %q\n", fs.Args())
		return 2
	}
	if *min2xx < 0 || *soMau < 0 {
		fmt.Fprintf(stderr, "-min-2xx và -mau-volatile không được âm (nhận %d, %d)\n", *min2xx, *soMau)
		return 2
	}

	var since time.Time
	if *sinceStr != "" {
		t, err := time.Parse(time.RFC3339, *sinceStr)
		if err != nil {
			fmt.Fprintf(stderr, "-since: %v\n", err)
			return 2
		}
		since = t
	}

	f, err := os.Open(*in)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	defer f.Close()
	d, mau, err := tallyDayDu(f, since, *soMau)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", *in, err)
		return 2
	}

	// Rule bắt buộc chưa có dòng nào vẫn hiện trong bảng (toàn số 0), để
	// bảng dán vào PR cho thấy rõ route đó chưa được so.
	for _, r := range require {
		if d[r] == nil {
			d[r] = &dem{}
		}
	}
	render(stdout, d)
	if *soMau > 0 {
		renderMau(stdout, mau)
	}

	lyDo := check(d, require, *min, *min2xx)
	for _, l := range lyDo {
		fmt.Fprintln(stderr, "KHÔNG ĐẠT: "+l)
	}
	if len(lyDo) > 0 {
		return 1
	}
	return 0
}
