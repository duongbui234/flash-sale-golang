.PHONY: test test-int lint sqlc schema run-api run-proxy

test:            ## unit test, không cần hạ tầng
	go test ./... -short

test-int:        ## integration test — cần docker compose đang chạy
	go test ./test/integration/... -v -count=1

# gofmt -l LUÔN exit 0 (chỉ liệt kê file), nên phải tự biến "có output" thành
# exit 1. KHÔNG dùng `| (! read)`: recipe chạy bằng /bin/sh — dash trên Ubuntu —
# và `read` không có tên biến là lỗi cú pháp của dash ("read: arg count", exit
# 2), `!` lật thành 0 ⇒ bước này từng LUÔN xanh. `|| exit 1` bắt thêm trường
# hợp chính gofmt lỗi (file hỏng cú pháp: danh sách rỗng nhưng không phải sạch).
#
# KHÔNG `gofmt -l .`: gofmt chỉ bỏ FILE bắt đầu bằng ".", vẫn đi vào THƯ MỤC
# ".*" — trong checkout gốc đó là .claude/worktrees/<agent>/ (bản sao repo của
# agent khác, có thể đang sửa dở) ⇒ đỏ vì file không thuộc cây này. find bỏ mọi
# thư mục ".*" (.git, .claude, .github...), đúng luật `./...` của go tool.
lint:
	go vet ./...
	@out="$$(find . -type d -name '.?*' -prune -o -type f -name '*.go' -exec gofmt -l {} +)" || exit 1; \
	if [ -n "$$out" ]; then \
		echo "gofmt: các file sau chưa format (sửa bằng gofmt -w):" >&2; \
		echo "$$out" >&2; \
		exit 1; \
	fi
	./scripts/lint-no-time-now.sh

sqlc:            ## regenerate từ đầu — xoá output cũ trước để bắt cả trường hợp xoá query
	# An toàn CHỈ VÌ db/gen hiện chỉ chứa output của sqlc — nếu sau này có
	# file viết tay đặt trong db/gen, glob này sẽ xoá nó không báo trước.
	# sqlc phải cùng version với header trong db/gen/*.go (hiện: v1.31.1) để
	# tránh diff giả do đổi version, không phải đổi schema/query.
	rm -f db/gen/*.go
	sqlc generate

schema:          ## sinh lại db/schema.sql từ Prisma migrations
	./scripts/schema-snapshot.sh

run-api:
	go run ./cmd/api

run-proxy:
	go run ./cmd/shadowproxy
