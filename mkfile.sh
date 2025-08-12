#!/usr/bin/env bash

r:
  go run cmd/kenr/main.go $1

gcc:
  go clean -testcache

t:
  go test ./...
