GO_IMAGE := golang:1.25
DOCKER_GO := docker run --rm -v $(PWD):/src -w /src -v mumu-go-cache:/go $(GO_IMAGE)

.PHONY: tidy test build zip deploy plan fmt vet clean

tidy:
	$(DOCKER_GO) go mod tidy

fmt:
	$(DOCKER_GO) gofmt -l -w .

vet:
	$(DOCKER_GO) go vet ./...

test:
	$(DOCKER_GO) go test -race ./...

build:
	$(DOCKER_GO) env GOOS=linux GOARCH=arm64 CGO_ENABLED=0 \
		go build -trimpath -tags lambda.norpc -o build/bootstrap ./cmd/agent

zip: build
	cd build && rm -f agent.zip && zip -q agent.zip bootstrap

plan: zip
	cd terraform && terraform init -upgrade=false && terraform plan

deploy: zip
	cd terraform && terraform init -upgrade=false && terraform apply

clean:
	rm -rf build/bootstrap build/agent.zip
