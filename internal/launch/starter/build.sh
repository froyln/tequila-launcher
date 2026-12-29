#!/bin/sh
# Makes starter.jar, which is in the repository so that building the launcher
# needs no Java. It needs a JDK that can still build for Java 8.
set -e
cd "$(dirname "$0")"
out=$(mktemp -d)
trap 'rm -r "$out"' EXIT
javac -Xlint:-options -source 8 -target 8 -g:none -d "$out" Starter.java
printf 'Automatic-Module-Name: tequila.starter\n' > "$out/manifest"
jar cfm starter.jar "$out/manifest" -C "$out" tequila
