# Creates environment with Go
FROM golang:1.26

# Set destination for COPY
WORKDIR /app

# Download Go modules
COPY go.mod go.sum* ./
RUN go mod download

# Copy the whole project
COPY . .

# Build
RUN CGO_ENABLED=0 GOOS=linux go build -o /task-scheduler-api

# Listening port
EXPOSE 8080

# Run
CMD [ "/task-scheduler-api" ]