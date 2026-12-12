package storage

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

type dongKy struct {
	Kind      string `json:"kind"`
	EndPoint  string `json:"endPoint"`
	Port      int    `json:"port"`
	UseSSL    bool   `json:"useSSL"`
	AccessKey string `json:"accessKey"`
	SecretKey string `json:"secretKey"`
	Region    string `json:"region"`
	Bucket    string `json:"bucket"`
	Key       string `json:"key"`
	Expires   int    `json:"expires"`
	Ms        int64  `json:"ms"`
	Mime      string `json:"mime"`
	Min       int64  `json:"min"`
	Max       int64  `json:"max"`
	ExpMs     int64  `json:"expMs"`
	Kq        json.RawMessage
	Loi       string `json:"loi"`
}

// TestKy_KhopCorpusMinioJS: URL ký PUT và form POST khớp từng byte minio-js
// 8.0.7 (scripts/probe/p-s3ky.mjs) — host/cổng/SSL, khoá có ký tự lạ, hai
// region, key có mọi lớp ký tự của uriEscape, key dài 1024/1025.
func TestKy_KhopCorpusMinioJS(t *testing.T) {
	f, err := os.Open("testdata/ky.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	n := 0
	for sc.Scan() {
		var d dongKy
		if err := json.Unmarshal(sc.Bytes(), &d); err != nil {
			t.Fatal(err)
		}
		n++
		s, err := MoiS3(CauHinhS3{Endpoint: d.EndPoint, Port: d.Port, SSL: d.UseSSL, AccessKey: d.AccessKey, SecretKey: d.SecretKey, Region: d.Region}, nil)
		if err != nil {
			t.Fatal(err)
		}
		luc := time.UnixMilli(d.Ms)
		switch d.Kind {
		case "put":
			u, err := s.KyPUT(context.Background(), d.Bucket, d.Key, d.Expires, luc)
			kiemLoi(t, n, d.Loi, err)
			if d.Loi == "" {
				var want string
				_ = json.Unmarshal(d.Kq, &want)
				if u != want {
					t.Fatalf("dòng %d put key %q:\n got %s\nwant %s", n, d.Key, u, want)
				}
			}
		case "post":
			p, err := s.KyPOST(context.Background(), d.Bucket, d.Key, time.UnixMilli(d.ExpMs), d.Min, d.Max, d.Mime, luc)
			kiemLoi(t, n, d.Loi, err)
			if d.Loi == "" {
				var want struct {
					PostURL  string      `json:"postURL"`
					FormData [][2]string `json:"formData"`
				}
				_ = json.Unmarshal(d.Kq, &want)
				if p.URL != want.PostURL {
					t.Fatalf("dòng %d post URL: got %s want %s", n, p.URL, want.PostURL)
				}
				g, _ := json.Marshal([][2]string(p.FormData))
				w, _ := json.Marshal(want.FormData)
				if string(g) != string(w) {
					t.Fatalf("dòng %d post key %q formData:\n got %s\nwant %s", n, d.Key, g, w)
				}
			}
		default:
			t.Fatalf("dòng %d kind lạ %q", n, d.Kind)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if n < 1000 {
		t.Fatalf("corpus chỉ %d dòng", n)
	}
}

func kiemLoi(t *testing.T, n int, loi string, err error) {
	t.Helper()
	switch {
	case loi == "" && err != nil:
		t.Fatalf("dòng %d: lỗi %v, Node không lỗi", n, err)
	case loi == "InvalidObjectNameError" && !errors.Is(err, ErrTenObject):
		t.Fatalf("dòng %d: muốn ErrTenObject, được %v", n, err)
	case loi != "" && loi != "InvalidObjectNameError":
		t.Fatalf("dòng %d: lỗi Node lạ %s", n, loi)
	}
}

func TestFormData_JSONGiuThuTu(t *testing.T) {
	b, err := json.Marshal(FormData{{"b", "1"}, {"a", "<2>"}})
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `{"b":"1","a":"\u003c2\u003e"}` {
		t.Fatalf("got %s", b)
	}
}

// TestRegion_HoiLocationVaNho: không khai region ⇒ GET ?location một lần
// (ký us-east-1), LocationConstraint rỗng ⇒ us-east-1, nhớ theo bucket.
func TestRegion_HoiLocationVaNho(t *testing.T) {
	var soLan int
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "location" || r.URL.Path != "/flashsale" {
			t.Errorf("request lạ %s %s", r.Method, r.URL)
		}
		soLan++
		auth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<LocationConstraint xmlns="http://s3.amazonaws.com/doc/2006-03-01/"></LocationConstraint>`))
	}))
	defer srv.Close()
	host, cong, _ := strings.Cut(strings.TrimPrefix(srv.URL, "http://"), ":")
	var p int
	_ = json.Unmarshal([]byte(cong), &p)
	s, err := MoiS3(CauHinhS3{Endpoint: host, Port: p, AccessKey: "a", SecretKey: "b"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		r, err := s.Region(context.Background(), "flashsale")
		if err != nil || r != "us-east-1" {
			t.Fatalf("region %q %v", r, err)
		}
	}
	if soLan != 1 {
		t.Fatalf("hỏi location %d lần", soLan)
	}
	if !strings.Contains(auth, "/us-east-1/s3/aws4_request") {
		t.Fatalf("auth %s", auth)
	}
}
