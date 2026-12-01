#: title: Quick start: register a mock and call it
# The Admin API (:8081) registers mocks; the Data Plane (:8080) serves them.
# The simplest mock: a method, a path and a response.
jq . mocks/hello.json
# bob registers it with his API key. The server sets him as the owner.
curl -s $ADMIN/mocks -H "$BOB" -H "$JSON" -d @mocks/hello.json | jq -c '{id, owner_id, method, path}'
# Any client calls it as it is: no special headers, no query string.
curl -si $DATA/hello
#! clear
# Next level, all optional: a path parameter, a query criterion, a template
# that echoes a request header, and a 200 ms delay.
jq . mocks/user.json
curl -s $ADMIN/mocks -H "$BOB" -H "$JSON" -d @mocks/user.json | jq -c '{id, owner_id, method, path}'
#! clear
# Call it: {{path.id | int}} is a JSON number, X-Trace echoes X-Request-Id.
time curl -si "$DATA/users/42?verbose=true" -H 'X-Request-Id: abc-123'
# The criterion restricts which requests match: without ?verbose=true, none does.
curl -s $DATA/users/42 | jq -c '.error | {code, message}'
# X-Request-Id is needed only because the template uses it. Without it,
# rendering fails.
curl -s "$DATA/users/42?verbose=true" | jq -c '.error | {code, message}'
#! pause 1
