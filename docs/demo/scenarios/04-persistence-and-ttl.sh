#: title: Persistence and TTL: mocks survive restarts, or expire on their own
# Mocks are stored on disk by default, so they survive a restart.
curl -s $ADMIN/mocks -H "$BOB" -H "$JSON" -d @mocks/health.json | jq -c '{path, owner_id, created_at}'
./server.sh restart
curl -s $DATA/health
#! clear
# With ttl_seconds, a mock expires on its own.
curl -s $ADMIN/mocks -H "$BOB" -H "$JSON" -d @mocks/flash-sale.json | jq -c '{path, ttl_seconds, expires_at}'
curl -s $DATA/flash-sale
sleep 10
curl -s $DATA/flash-sale | jq -c '.error | {code, message}'
#! pause 1
