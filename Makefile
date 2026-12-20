.PHONY: build run server share test check clean linux-arm64 windows mac install uninstall

BINARY := rentbill
PORT ?= 8080
HOST ?= 127.0.0.1

build:
	CGO_ENABLED=0 go build -o $(BINARY) .

run: build
	CGO_ENABLED=0 ./$(BINARY) -port $(PORT) -host $(HOST)

server: build
	CGO_ENABLED=0 ./$(BINARY) -server -port $(PORT) -host $(HOST)

share: build
	CGO_ENABLED=0 ./$(BINARY) -share -port $(PORT) -host 0.0.0.0

test:
	CGO_ENABLED=0 go test -v ./...

check:
	CGO_ENABLED=0 go vet ./...
	gofmt -l .
	$(MAKE) check-js

check-js:
	@for f in public/js/*.js public/js/views/*.js; do \
		node --check "$$f" || exit 1; \
	done
	@echo "JS syntax OK"

clean:
	rm -f $(BINARY)
	rm -rf data/

linux-arm64:
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o $(BINARY)-linux-arm64 .

windows:
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o $(BINARY).exe .

mac:
	CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -o $(BINARY)-mac .

install: build
	sudo cp $(BINARY) /usr/local/bin/
	printf '%s\n' \
		'[Unit]' \
		'Description=RentBill Rental Billing Server' \
		'After=network.target' \
		'' \
		'[Service]' \
		'Type=simple' \
		'ExecStart=/usr/local/bin/rentbill -share -port 8080 -host 0.0.0.0' \
		'Restart=always' \
		'RestartSec=5' \
		'Environment=RENTBILL_DB_PATH=/var/lib/rentbill/rentbill.db' \
		'' \
		'[Install]' \
		'WantedBy=multi-user.target' | sudo tee /etc/systemd/system/rentbill.service > /dev/null
	sudo systemctl daemon-reload
	sudo systemctl enable rentbill.service
	sudo systemctl start rentbill.service

uninstall:
	sudo systemctl stop rentbill.service 2>/dev/null || true
	sudo systemctl disable rentbill.service 2>/dev/null || true
	sudo rm -f /etc/systemd/system/rentbill.service
	sudo systemctl daemon-reload
	sudo rm -f /usr/local/bin/$(BINARY)
