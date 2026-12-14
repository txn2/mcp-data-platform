#!/bin/sh
# Prints the docker run option that keeps the data of the throwaway Postgres
# started from image $1 in memory, or nothing on a CI runner. See PG_IN_MEMORY
# in the Makefile.
set -eu
[ -z "${CI:-}" ] || exit 0
case "$1" in
  *pg18* | postgres:18*) dir=/var/lib/postgresql ;;
  *) dir=/var/lib/postgresql/data ;;
esac
echo "--tmpfs $dir:size=${PG_MEMORY_SIZE:-6g}"
