default: build

build:
	go build -o terraform-provider-nomploy .

# Unit tests + acceptance tests against the in-memory fake API (needs `terraform` on PATH).
test:
	TF_ACC=1 go test ./... -count=1

docs:
	go run github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs@latest generate --provider-name nomploy

.PHONY: default build test docs
