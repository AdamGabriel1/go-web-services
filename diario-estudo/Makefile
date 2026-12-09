BIN := diario-estudo

.PHONY: build run test clean

build:
	go build -trimpath -ldflags "-s -w" -o $(BIN) .

run: build
	./$(BIN) -addr 127.0.0.1:8000 -db diario.db

test:
	test -z "$$(gofmt -l .)"
	go vet ./...
	go test -race ./...

clean:
	rm -f $(BIN)
