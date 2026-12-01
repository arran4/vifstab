#!/usr/bin/env bash
# Release-only orchestration; uses Go's module metadata and standard GNU tools.
set -euo pipefail
export LC_ALL=C
cd "$(dirname "${BASH_SOURCE[0]}")/.."

case "${1-}" in
    ""|--check) ;;
    *) echo "usage: $0 [--check]" >&2; exit 2 ;;
esac
if (( $# > 1 )); then exit 2; fi

work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
target=THIRD_PARTY_NOTICES.txt
template='{{if not .Main}}{{.Path}}{{"\t"}}{{.Dir}}{{end}}'

go mod download all
go list -m -f "$template" all > "$work/modules"
# Generated source incorporates the generator's templates even when the
# generator is not a runtime dependency. Read its pin from go:generate.
generator=$(sed -n 's|^//go:generate go run github.com/arran4/go-subcommand/cmd/gosubc\(@v[^ ]*\) .*|github.com/arran4/go-subcommand\1|p' generate.go)
if [[ -z "$generator" || "$generator" == *$'\n'* ]]; then
    echo "expected one pinned go-subcommand generator directive" >&2
    exit 1
fi
go mod download "$generator"
go list -m -f "$template" "$generator" >> "$work/modules"
sort -u "$work/modules" > "$work/sorted"

{
    printf '%s\n\n' 'Third-party notices' 'License texts from the Go module graph (including build/test modules), generated CLI templates and Go standard library. Not every listed module is linked into the executable. Versions and integrity are recorded in the module graph and generator pin.'
    printf '%s\n\n' 'Go standard library' LICENSE
    cat -- "$(go env GOROOT)/LICENSE"
    printf '\n\n'
    while IFS=$'\t' read -r module dir; do
        [[ -n "$module" ]] || continue
        if [[ -z "$dir" || ! -d "$dir" ]]; then
            echo "missing module directory: $module" >&2
            exit 1
        fi
        printf '%s\n\n' "$module"
        find "$dir" -type f \( -iname 'license*' -o -iname 'licence*' -o -iname 'copying*' -o -iname 'notice*' -o -iname 'copyright*' \) -print0 | sort -z > "$work/files"
        if [[ ! -s "$work/files" ]]; then
            echo "no license/notice files found for $module; manual review required" >&2
            exit 1
        fi
        while IFS= read -r -d '' file; do
            printf '%s\n\n' "${file#"$dir"/}"
            cat -- "$file"
            printf '\n\n'
        done < "$work/files"
    done < "$work/sorted"
} > "$work/notices"

if [[ "${1-}" == --check ]]; then
    cmp -- "$target" "$work/notices"
else
    install -m 0644 -- "$work/notices" "$target"
fi
