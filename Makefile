.PHONY: test test-int lint sqlc schema run-api run-proxy

test:            ## unit test, không cần hạ tầng
	go test ./... -short

test-int:        ## integration test — cần docker compose đang chạy
	go test ./test/integration/... -v -count=1

lint:
	go vet ./...
	gofmt -l . | tee /dev/stderr | (! read)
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
