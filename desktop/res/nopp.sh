#!/bin/sh
# windres "preprocessor" that just prints the .rc file (no C preprocessor needed: the .rc uses no macros)
for a in "$@"; do f="$a"; done
cat "$f"
