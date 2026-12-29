package notification

import (
	"embed"
	"html/template"
	"strings"
)

//go:embed mau/*.html
var fsMau embed.FS

// mauThu: mỗi email là khung chung cộng phần thân của nó.
var mauThu = func() map[string]*template.Template {
	ra := map[string]*template.Template{}
	for _, ten := range []string{"dat", "tra-tien", "giao", "huy", "hoan-tien"} {
		ra[ten] = template.Must(template.ParseFS(fsMau, "mau/khung.html", "mau/"+ten+".html"))
	}
	return ra
}()

// thuMau là một email chưa dựng HTML.
type thuMau struct {
	TieuDe string
	mau    string // khoá của mauThu
	du     duLieuThu
}

// duLieuThu: trường rỗng thì mẫu bỏ câu dùng nó.
type duLieuThu struct {
	TieuDe, FrontendURL  string // HTML điền
	ID, SoDon            string
	Tien, MaVanDon, LyDo string
}

func (t thuMau) HTML(frontendURL string) (string, error) {
	d := t.du
	d.TieuDe, d.FrontendURL = t.TieuDe, strings.TrimRight(frontendURL, "/")
	var b strings.Builder
	if err := mauThu[t.mau].ExecuteTemplate(&b, "khung.html", d); err != nil {
		return "", err
	}
	return b.String(), nil
}
