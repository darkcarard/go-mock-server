# Shell variables shared by the demo scenarios. Source it from bash:
#
#   source docs/demo/env.sh
#
# The keys are demo values from keys.json. Never use them outside a demo.

DEMO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
export DEMO_DIR
export MOCKSERVER_ADMIN_KEYS_FILE="$DEMO_DIR/keys.json"

# Listeners: the defaults, unless already set.
export MOCKSERVER_ADMIN_ADDR="${MOCKSERVER_ADMIN_ADDR:-127.0.0.1:8081}"
export MOCKSERVER_DATA_ADDR="${MOCKSERVER_DATA_ADDR:-127.0.0.1:8080}"

ADMIN="http://$MOCKSERVER_ADMIN_ADDR/admin/v1"
DATA="http://$MOCKSERVER_DATA_ADDR"

ALICE='Authorization: Bearer alice-key-0123456789abcdefghijklmnop' # admin
BOB='Authorization: Bearer bob-key-0123456789abcdefghijklmnopqr'    # editor
CAROL='Authorization: Bearer carol-key-0123456789abcdefghijklmnop'  # editor
JSON='Content-Type: application/json'

# Demo niceties: curl ends every response with a newline (.curlrc), and
# `time` prints only the elapsed time.
export CURL_HOME="$DEMO_DIR"
TIMEFORMAT='took %3Rs'
