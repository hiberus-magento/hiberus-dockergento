#!/usr/bin/env bash
#
# hm-migration-shim
#
# A 1.x `hm update` runs this right after its git pull. When that pull brought hm 2.0, there is no
# completion to generate here any more: say how to install hm 2 and let the update finish.
#
"$(dirname "${BASH_SOURCE[0]}")/bin/run" 2>&1
exit 0
