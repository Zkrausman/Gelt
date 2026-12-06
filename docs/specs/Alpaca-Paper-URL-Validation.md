---
type: Specification
title: Paper endpoint URL validation candidate
timestamp: 2026-12-05T00:00:00Z
---

## Scope

M2 introduces an isolated, pure configuration validator; it does not read
APCA_API_BASE_URL or any credentials, register a provider, or issue requests.
The current base does not contain an Alpaca environment configuration seam.

## Implemented behavior

`pkg/config/paper_url.go` accepts only the exact HTTPS paper endpoint with
an optional root slash or /v2 suffix (with or without its final slash).
All accepted forms return the same unversioned base. Every other input returns
an empty result and a fixed error that does not reproduce the input. Explicit
ports, alternate hosts, user information, queries, fragments, encoded and
noncanonical paths, and whitespace are rejected.

`pkg/config/paper_url_test.go` exercises the accepted forms and synthetic
rejected inputs without any provider or network interaction.

## Verification

Go 1.26.1 (Linux): the focused unit test, `go test -race ./...`,
`go vet ./...`, and `go build ./...` passed. Independent review and
remaining release gates are separate from this candidate; no integration
or activation is claimed.
