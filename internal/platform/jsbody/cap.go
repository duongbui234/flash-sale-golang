package jsbody

import "iter"

// CacCap duyệt các cặp (key, giá trị) của object theo thứ tự Object.keys —
// cùng kết quả với Keys rồi Lay từng key, nhưng O(n) thay vì O(n²) (Lay tìm
// key tuyến tính). jsquery.DoSau đi qua mọi giá trị của thân: thân 100 kB có
// thể là một object ~11 900 key. Kiểu khác object ⇒ không cặp nào. Key dạng
// WTF-8; giá trị là Value bất biến, nên không ai sửa được cây đã parse.
func (v Value) CacCap() iter.Seq2[string, Value] {
	return func(yield func(string, Value) bool) {
		if v.Kieu() != KieuObject {
			return
		}
		for i, k := range v.n.keys {
			if !yield(k, v.n.vals[i]) {
				return
			}
		}
	}
}
