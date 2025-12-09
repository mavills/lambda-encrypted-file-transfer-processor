.PHONY: build build-lambda test clean lint

# Build the lambda binary for Amazon Linux 2023 (ARM64)
build-lambda:
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -ldflags="-s -w" -o bootstrap cmd/lambda/main.go cmd/lambda/request.go

# Build for AMD64 (x86_64)
build-lambda-amd64:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o bootstrap cmd/lambda/main.go cmd/lambda/request.go

# Build for local development
build:
	go build -o bin/lambda cmd/lambda/main.go cmd/lambda/request.go

# Run all tests
test:
	go test -v ./...

# Run tests with coverage
test-coverage:
	go test -v -coverprofile=coverage.out ./...
	go tool cover -html=coverage.out -o coverage.html

# Run linter
lint:
	go vet ./...
	@if command -v golangci-lint > /dev/null; then \
		golangci-lint run; \
	fi

# Clean build artifacts
clean:
	rm -f bootstrap bin/lambda coverage.out coverage.html

# Download dependencies
deps:
	go mod download
	go mod tidy

# Create a zip file for Lambda deployment
package: build-lambda
	zip -j lambda.zip bootstrap

