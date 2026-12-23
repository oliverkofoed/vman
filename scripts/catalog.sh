#!/bin/bash
# Run on a trusted amd64 Linux builder after scripts/bundle.sh.
set -euo pipefail
cd "$(dirname "$0")/.."
dest=${1:?pass an absolute catalog directory}
test "${dest:0:1}" = / && test "$dest" != /
test "$(id -u)" = 0
test "$(uname -m)" = x86_64
mkdir -p -m700 "$dest"
build=$PWD/.build
export HOME="$build/home" TMPDIR="$build/tmp"
mkdir -p "$HOME" "$TMPDIR"
export GOCACHE=$build/cache/go GOMODCACHE=$build/go/pkg/mod
export GOTOOLCHAIN=local GOENV=off CGO_ENABLED=0
go build -trimpath -buildvcs=false -o "$build/guest" ./cmd/guest
stage=$(mktemp -d "$build/catalog.XXXXXXXX")
install "$build/guest" "$stage/guest"
ln -s "$build/artifacts" "$stage/artifacts"
for suite in trixie noble; do
 bash scripts/image.sh "$stage" "$suite"
done
python3 -B - "$stage" "$dest" <<'PY'
import os,sys,hashlib,gzip,shutil,json
stage,dest=sys.argv[1:]
manifest=[]
for suite, key, name, os_name in [('trixie','debian-stable','Debian 13','Debian'),('noble','ubuntu-lts','Ubuntu 24.04 LTS','Ubuntu')]:
    image=os.path.join(stage,suite+'.ext4')
    with open(image,'rb') as f:
        digest=hashlib.file_digest(f,'sha256').hexdigest()
    filename=suite+'-'+digest[:16]+'.ext4.gz'
    with open(image,'rb') as src, gzip.open(os.path.join(dest,filename),'wb',compresslevel=1) as dst:
        shutil.copyfileobj(src,dst)
    manifest.append(dict(guestVersion=2,id=key,name=name,os=os_name,version=suite+'-'+digest[:10],sha256=digest,bytes=os.stat(image).st_size,url=filename))
with open(os.path.join(dest,'images.json.tmp'),'w') as f:
    json.dump(manifest,f,indent=2)
os.replace(os.path.join(dest,'images.json.tmp'),os.path.join(dest,'images.json'))
shutil.rmtree(stage)
PY
