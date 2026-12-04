#!/bin/bash

docker compose -f docker-compose-local.yml --profile tests build storage-bridge-tests
docker compose -f docker-compose-local.yml --profile tests run --rm storage-bridge-tests
