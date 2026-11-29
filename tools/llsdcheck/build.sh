#!/bin/sh
# Builds llsdcheck against a viewer build tree (Linux), for checking sl-leap-chat-tui's
# LLSD code against the viewer's. Usage:
#
#   tools/llsdcheck/build.sh /path/to/viewer /path/to/viewer/build-Linux-ninja
#   SL_LEAP_CHAT_TUI_LLSDCHECK=$PWD/llsdcheck go test ./internal/llsd/
set -eu
viewer=${1:?viewer source dir}
build=${2:?viewer build dir}
config=${3:-RelWithDebInfo}
vcpkg=${VCPKG:-$(dirname "$(dirname "$(ls -d "$build"/vcpkg_installed/x64-linux*/include/tracy | head -n1)")")}
here=$(dirname "$0")
out=${OUT:-./llsdcheck}

c++ -std=c++23 -O1 -fsigned-char -pthread \
    -DLL_LINUX=1 -DLINUX -DLL_RELEASE=1 -DLL_RELEASE_WITH_DEBUG_INFO=1 -DADDRESS_SIZE=64 \
    -DBOOST_BIND_GLOBAL_PLACEHOLDERS -DLL_PROFILER_CONFIGURATION=2 -DTRACY_ENABLE \
    -DTRACY_ONLY_LOCALHOST -DTRACY_ON_DEMAND -D_GNU_SOURCE -D_REENTRANT \
    -I"$viewer/indra/llcommon" \
    -isystem "$vcpkg/include/apr-1" -isystem "$vcpkg/include" -isystem "$vcpkg/include/tracy" \
    "$here/llsdcheck.cpp" -o "$out" \
    "$build/llcommon/$config/libllcommon.a" \
    -Wl,--start-group "$vcpkg"/lib/*.a -Wl,--end-group \
    -ldl -lrt -lpthread
echo "built $out"
