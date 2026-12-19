# Contributing

Bug reports and pull requests are welcome.

Before opening a pull request, make sure `gofmt -l .`, `make vet`,
`make lint` and `make test` are clean (CI also runs `govulncheck`). See
[Building](README.md#building) for the toolchain.

To add support for a vendor, open an issue first and say which hardware you
can test it on: a vendor is added only once it has been tried on real
hardware.
