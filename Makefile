.PHONY: build test serve register

PORT ?= 8080

build:
	mkdir -p bin
	go build -o bin/trackerator .

test:
	go test ./...

serve: build
	./bin/trackerator serve -port "$(PORT)"

register:
	ln -s $(shell pwd)/bin/trackerator $(HOME)/bin/trackerator
