# Vendored Scalar bundle

`standalone.js` is the Scalar API Reference browser bundle.

| | |
|---|---|
| Package | [`@scalar/api-reference`](https://www.npmjs.com/package/@scalar/api-reference) |
| Version | `1.89.0` |
| Source | <https://cdn.jsdelivr.net/npm/@scalar/api-reference@1.89.0/dist/browser/standalone.js> |
| Licence | MIT — see `LICENSE` next to this file |
| Copyright | Copyright (c) 2023-present Scalar |
| MD5 | `154baa8ba55a07d09e9a64cac41b384b` |
| Size | 4,904,677 bytes |

## Why it is vendored

The documentation portal has to work with no internet connection. That
is the same rule P2's dashboard follows: no npm, no `node_modules`, no
build step. The bundle is committed once and embedded into the binary
with `//go:embed`, so the portal is a single file that runs anywhere.

Loading the bundle from a CDN would keep the repository smaller, but the
documentation would then be useless exactly when it is most needed — on
a plane, on a train, or behind a proxy that blocks the CDN.

## How to update it

```bash
VERSION=1.89.0
DIR=tools/apidocs/internal/portal/ui/scalar

curl -sL -o "$DIR/standalone.js" \
  "https://cdn.jsdelivr.net/npm/@scalar/api-reference@$VERSION/dist/browser/standalone.js"
curl -sL -o "$DIR/LICENSE" \
  "https://cdn.jsdelivr.net/npm/@scalar/api-reference@$VERSION/LICENSE"

# Check that it is the file you think it is.
node --check "$DIR/standalone.js"
md5 -q "$DIR/standalone.js"
```

Then update the version, the checksum and the size in this file, and
say in the commit message which version it moved from and to.
