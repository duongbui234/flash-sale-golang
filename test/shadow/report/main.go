// Command report đọc test/shadow/results.jsonl (shadowproxy ghi, mỗi cặp
// Nest/Go một dòng) và in bảng Markdown theo rule: tổng, match, diff,
// diff_volatile, skip_429, skip_304, skip_nest_error, go_error — spec §6.3.
// skip_nest_error (leg Nest lỗi, không mirror) hiện riêng, không tính vào ngưỡng.
//
//	go run ./test/shadow/report -since 2026-09-20T03:00:00Z \
//	    -require "GET /api/v1/categories/tree" -min 200
//
// Exit 0: đạt (hoặc không có -require). Exit 1: một rule trong -require có
// match < -min, hoặc diff + go_error > 0. Exit 2: dùng sai cờ hoặc không đọc
// được đầu vào.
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
	d, err := tally(f, since)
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

	lyDo := check(d, require, *min)
	for _, l := range lyDo {
		fmt.Fprintln(stderr, "KHÔNG ĐẠT: "+l)
	}
	if len(lyDo) > 0 {
		return 1
	}
	return 0
}
