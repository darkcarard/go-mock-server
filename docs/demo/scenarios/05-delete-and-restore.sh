#: title: Delete, restore and bulk delete
# A deleted mock stays restorable for the retention period (24 h by default).
ID=$(curl -s $ADMIN/mocks -H "$BOB" -H "$JSON" -d @mocks/health.json | jq -r .id); echo $ID
curl -s -o /dev/null -w '%{http_code}\n' -X DELETE $ADMIN/mocks/$ID -H "$BOB"
curl -s $DATA/health | jq -c '.error | {code, message}'
curl -s -X POST $ADMIN/mocks/$ID/restore -H "$BOB" | jq -c '{id, deleted_at}'
curl -s $DATA/health
#! clear
# A test suite registers its mocks in its own namespace...
for p in cart orders payments; do jq --arg p /$p '.path = $p' mocks/suite-a.json | curl -s $ADMIN/mocks -H "$BOB" -H "$JSON" -d @- | jq -c '{namespace, path, owner_id}'; done
# ...and alice adds one of her own there.
jq '.path = "/audit"' mocks/suite-a.json | curl -s $ADMIN/mocks -H "$ALICE" -H "$JSON" -d @- | jq -c '{namespace, path, owner_id}'
# bob cleans the namespace up: his mocks go, alice's is skipped.
curl -s -X DELETE "$ADMIN/mocks?namespace=suite-a" -H "$BOB" | jq
#! pause 1
