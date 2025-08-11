#!/usr/bin/env bash

r:
  go run cmd/kenr/main.go

gcc:
  go clean -testcache

t:
  go test ./...
