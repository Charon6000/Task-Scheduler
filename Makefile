include .env
export

run:
	go run .

build:
	docker compose up --build

up:
	docker compose up

down:
	docker compose down

migrate up:
	migrate -path migrations -database "$(DATABASE_URL)" up
	migrate -path migrations -database "$(TEST_DATABASE_URL)" up

migrate down:
	migrate -path migrations -database "$(DATABASE_URL)" down
	migrate -path migrations -database "$(TEST_DATABASE_URL)" down

migrate create:
	migrate create -ext sql -dir migrations -seq create_jobs