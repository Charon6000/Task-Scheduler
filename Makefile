include .env
export

run:
	go run .

docker-build:
	docker compose up --build

docker-up:
	docker compose up

migrate-up:
	migrate -path migrations -database "$(DATABASE_URL)" up

migrate-down:
	migrate -path migrations -database "$(DATABASE_URL)" down

migrate-create:
	migrate create -ext sql -dir migrations -seq create_jobs