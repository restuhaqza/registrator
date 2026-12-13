FROM golang:1.27.5-alpine3.25 AS builder
WORKDIR /go/src/github.com/restuhaqza/registrator/
COPY . .
RUN \
	apk add --no-cache git \
	&& CGO_ENABLED=0 GOOS=linux go build \
		-a -installsuffix cgo \
		-ldflags "-X main.Version=$(cat VERSION)" \
		-o bin/registrator \
		.

FROM alpine:3.25
RUN apk add --no-cache ca-certificates
COPY --from=builder /go/src/github.com/restuhaqza/registrator/bin/registrator /bin/registrator

ENTRYPOINT ["/bin/registrator"]
