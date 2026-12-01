#: title: Matching: precedence, criteria, namespaces and random delays
# Four mocks for GET /users/...: a static path, a parameter, a header criterion
# and another namespace.
for f in mocks/users-*.json; do curl -s $ADMIN/mocks -H "$BOB" -H "$JSON" -d @$f | jq -c '{namespace, path, headers: .match.headers}'; done
#! clear
# A static segment beats a parameter.
curl -s $DATA/users/me
curl -s $DATA/users/7
# With the same path shape, more match criteria win.
curl -s $DATA/users/7 -H 'X-Env: qa'
# X-Mock-Namespace selects another namespace, isolated from default.
curl -s $DATA/users/7 -H 'X-Mock-Namespace: checkout'
# That mock waits a random 100 to 600 ms before it answers.
for i in 1 2 3; do time curl -s $DATA/users/7 -H 'X-Mock-Namespace: checkout'; done
#! clear
# A request with both X-Env: qa and X-Tenant: acme would tie between two
# mocks, so a mock that allows such a tie is rejected.
jq -c .match mocks/tenant-ambiguous.json
curl -s $ADMIN/mocks -H "$BOB" -H "$JSON" -d @mocks/tenant-ambiguous.json | jq
#! pause 1
