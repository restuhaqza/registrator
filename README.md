# Registrator

Service registry bridge for Docker.

[![CI](https://github.com/restuhaqza/registrator/actions/workflows/ci.yml/badge.svg)](https://github.com/restuhaqza/registrator/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/restuhaqza/registrator)](https://github.com/restuhaqza/registrator/releases)
<br /><br />

Registrator automatically registers and deregisters services for any Docker
container by inspecting containers as they come online. Registrator
supports pluggable service registries. This fork includes backends for:

- Consul's service catalog over `consul://`, `consul-tls://` and `consul-unix://`
- Consul's key-value store over `consulkv://` and `consulkv-unix://`
- etcd over `etcd://`, which uses the v2 API when the server still serves it
  and the v3 API otherwise, and `etcdv3://`, which forces the v3 API
- ZooKeeper over `zookeeper://`
- SkyDNS 2 over `skydns2://`

SkyDNS 2 is a dead end: its upstream project is unmaintained and the backend
needs the etcd v2 API, which etcd 3.5 only serves with `--enable-v2` and etcd
3.6 removed. The etcd v2 API is likewise gone from etcd 3.6 and later;
`etcd://` falls back to v3 there, but `skydns2://` cannot work against those
servers.

## This Fork

This is a maintained fork of
[gliderlabs/registrator](https://github.com/gliderlabs/registrator), which is
no longer maintained upstream. Changes are listed in
[CHANGELOG.md](CHANGELOG.md) and published on the
[releases page](https://github.com/restuhaqza/registrator/releases).

The module requires Go 1.26.10 or newer and pins the Go 1.27.5 toolchain. The
image is built with `golang:1.27.5-alpine3.25` and runs on `alpine:3.25`.

Consul is tested against 0.2.1 through 2.1.1, and registration and
deregistration work across that range. Checks need a newer agent: HTTP and
HTTPS checks and the initial check status on 0.5 or newer, TCP checks on 0.6,
check deregistration on 0.7, HTTP check methods on 0.8.4, script and command
checks on 1.0.0, gRPC checks on 1.0.5, and service metadata on 1.1.0. All
current features need 1.1.0 or newer. 2.1.1 is the newest version verified;
later releases are untested, and agents older than a feature's floor drop or
reject the fields they do not know.

The upstream user guide, which is not forked here, is at
https://github.com/gliderlabs/registrator/tree/master/docs. The former
`gliderlabs.com/registrator` site no longer resolves. Fork-specific behavior
is documented in [docs/user/backends.md](docs/user/backends.md).

## Getting Registrator

Images for this fork are published to GitHub Container Registry:

	$ docker pull ghcr.io/restuhaqza/registrator:latest

`latest` follows the newest release, `master` tracks the default branch,
`sha-<commit>` pins a build, and version tags such as `v7.5.0` pin a release.
The GHCR package is private by default, so pulls need a token with
`read:packages` until its visibility is changed.

The upstream image remains available as `gliderlabs/registrator` on Docker Hub.

## Using Registrator

The quickest way to see Registrator in action is the upstream
[Quickstart](https://github.com/gliderlabs/registrator/blob/master/docs/user/quickstart.md).
Otherwise, jump to the upstream [Run
Reference](https://github.com/gliderlabs/registrator/blob/master/docs/user/run.md).
Typically, running this fork looks like this:

    $ docker run -d \
        --name=registrator \
        --net=host \
        --volume=/var/run/docker.sock:/tmp/docker.sock \
        ghcr.io/restuhaqza/registrator:latest \
          consul://localhost:8500

## CLI Options
```
Usage of /bin/registrator:
  /bin/registrator [options] <registry URI>

  -cleanup
    	Remove dangling services
  -deregister string
    	Deregister exited services "always" or "on-success" (default "always")
  -explicit
    	Only register containers which have SERVICE_NAME label set
  -internal
    	Use internal ports instead of published ones
  -ip string
    	IP for ports mapped to the host
  -resync int
    	Frequency with which services are resynchronized
  -retry-attempts int
    	Max retry attempts to establish a connection with the backend. Use -1 for infinite retries
  -retry-interval int
    	Interval (in millisecond) between retry-attempts. (default 2000)
  -tags string
    	Append tags for all registered services (supports Go template)
  -ttl int
    	TTL for services (default is no expiry)
  -ttl-refresh int
    	Frequency with which service TTLs are refreshed
  -useIpFromLabel string
    	Use IP which is stored in a label assigned to the container
```

## Contributing

Pull requests are welcome! We recommend getting feedback before starting by
opening a [GitHub issue](https://github.com/restuhaqza/registrator/issues).

Also check out the Developer Guide on [Contributing
Backends](docs/dev/backends.md) and [Staging
Releases](docs/dev/releases.md).

## Sponsors and Thanks

Big thanks to Weave for sponsoring, Michael Crosby for
[skydock](https://github.com/crosbymichael/skydock), and the Consul mailing list
for inspiration.

For a full list of sponsors, see [SPONSORS](SPONSORS).

## License

MIT
