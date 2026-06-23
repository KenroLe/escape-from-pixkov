.PHONY: server client build

server:
	cd server && go run .

client:
	cd client && go run . $(NAME)

build:
	cd server && go build -o ../bin/server .
	cd client && go build -o ../bin/client .
