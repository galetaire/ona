# Builds onad (go/), Ona's engine, into the app, in a Go container. Run it
# before gradlew whenever go/ or the inbox package changes:
#
#   .\scripts\build-go.ps1
#
# Outputs (git-ignored, rebuilt from source):
#   app/src/main/jniLibs/<abi>/libonad.so   the engine, one per ABI
#   app/src/main/assets/icann-tlds.txt      IANA's TLD list, fresh
# The engine is named lib*.so so that Android installs it next to the app's
# native libraries, the one place an app may run its own programs from.
# The steps themselves are in build-go.sh.
$ErrorActionPreference = "Stop"
$app = Split-Path -Parent $PSScriptRoot
$repo = Resolve-Path (Join-Path $app "..\..")

docker run --rm -v "${repo}:/src" -v ona-gomod:/go/pkg/mod golang:1.27-alpine sh /src/apps/ona-android/scripts/build-go.sh
if ($LASTEXITCODE -ne 0) { throw "Go build failed ($LASTEXITCODE)" }
