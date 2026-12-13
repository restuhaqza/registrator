NAME=registrator
VERSION=$(shell cat VERSION)
DEV_RUN_OPTS ?= consul:
REPO ?= restuhaqza/$(NAME)
RELEASE_TARGET ?= $(shell git rev-parse --abbrev-ref HEAD)

dev:
	docker build -f Dockerfile.dev -t $(NAME):dev .
	docker run --rm \
		-v /var/run/docker.sock:/tmp/docker.sock \
		$(NAME):dev /bin/registrator $(DEV_RUN_OPTS)

build:
	mkdir -p build
	docker build -t $(NAME):$(VERSION) .
	docker save $(NAME):$(VERSION) | gzip -9 > build/$(NAME)_$(VERSION).tgz

release:
	rm -rf release && mkdir release
	cp build/* release
	gh release create $(VERSION) release/* \
		--repo $(REPO) \
		--target $(RELEASE_TARGET) \
		--title $(VERSION) \
		--generate-notes

docs:
	boot2docker ssh "sync; sudo sh -c 'echo 3 > /proc/sys/vm/drop_caches'" || true
	docker run --rm -it -p 8000:8000 -v $(PWD):/work gliderlabs/pagebuilder mkdocs serve

.PHONY: build release docs
