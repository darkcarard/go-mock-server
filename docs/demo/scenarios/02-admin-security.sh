#: title: Admin API security: keys, duplicates, ownership and locks
# Every Admin endpoint needs an API key, reads included.
curl -s $ADMIN/mocks | jq -c
# bob (editor) registers a mock and keeps its ID.
ID=$(curl -s $ADMIN/mocks -H "$BOB" -H "$JSON" -d @mocks/health.json | jq -r .id); echo $ID
# The same signature again is a duplicate. Updates go through PUT only.
curl -s $ADMIN/mocks -H "$BOB" -H "$JSON" -d @mocks/health.json | jq -c '.error | {code, message}'
#! clear
# carol (another editor) can read bob's mock, but not delete it.
curl -s $ADMIN/mocks/$ID -H "$CAROL" | jq -c '{id, owner_id, locked}'
curl -s -X DELETE $ADMIN/mocks/$ID -H "$CAROL" | jq -c '.error | {code, message}'
# bob locks it. Now not even its owner can delete it.
curl -s -X POST $ADMIN/mocks/$ID/lock -H "$BOB" | jq -c '{id, locked}'
curl -s -X DELETE $ADMIN/mocks/$ID -H "$BOB" | jq -c '.error | {code, message}'
# alice (admin) may unlock and delete any mock: 204 No Content.
curl -s -X POST $ADMIN/mocks/$ID/unlock -H "$ALICE" | jq -c '{id, locked}'
curl -s -o /dev/null -w '%{http_code}\n' -X DELETE $ADMIN/mocks/$ID -H "$ALICE"
#! pause 1
