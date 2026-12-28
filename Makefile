# .env is optional so that targets such as `make test` work without it
-include .env
export

.PHONY: run test docker-build docker-up docker-down migrate-up migrate-down migrate-create

run:
	go run .

# Tests that need a database are skipped when TEST_DATABASE_URL is not set
test:
	go test -race -count=1 ./...

docker-build:
	docker compose up --build

docker-up:
	docker compose up

docker-down:
	docker compose down

migrate-up:
	migrate -path migrations -database "$(DATABASE_URL)" up
	migrate -path migrations -database "$(TEST_DATABASE_URL)" up

migrate-down:
	migrate -path migrations -database "$(DATABASE_URL)" down
	migrate -path migrations -database "$(TEST_DATABASE_URL)" down

migrate-create:
	migrate create -ext sql -dir migrations -seq create_jobs
