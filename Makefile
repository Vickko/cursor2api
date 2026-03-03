.PHONY: build proto clean

BINARY := cursor2api

build:
	go build -o $(BINARY) ./cmd/cursor2api

proto:
	protoc --go_out=. --go_opt=paths=source_relative proto/message.proto
	mv proto/message.pb.go gen/cursorpb/message.pb.go

clean:
	rm -f $(BINARY)

run: build
	./$(BINARY)

docker:
	docker build -t cursor2api .
