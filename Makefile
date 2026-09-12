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
	rm -f db/gen/*.go
	sqlc generate

schema:          ## sinh lại db/schema.sql từ Prisma migrations
	./scripts/schema-snapshot.sh

run-api:
	go run ./cmd/api

run-proxy:
	go run ./cmd/shadowproxy
