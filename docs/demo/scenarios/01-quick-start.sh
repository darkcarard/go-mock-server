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
ID=$(curl -s $ADMIN/mocks -H "$BOB" -H "$JSON" -d @mocks/user.json | jq -r .id); echo $ID
#! clear
# Call it: {{path.id | int}} is a JSON number, X-Trace echoes X-Request-Id.
time curl -si "$DATA/users/42?verbose=true" -H 'X-Request-Id: abc-123'
# The criterion restricts which requests match: without ?verbose=true, none does.
curl -s $DATA/users/42 | jq -c '.error | {code, message}'
# X-Request-Id is needed only because the template uses it. Without it,
# rendering fails.
curl -s "$DATA/users/42?verbose=true" | jq -c '.error | {code, message}'
#! clear
# The fix: give the placeholder a default for clients that do not send it.
jq -c .response.headers mocks/user-default.json
# PUT replaces the mock's definition, keeping its ID and owner.
curl -s -X PUT $ADMIN/mocks/$ID -H "$BOB" -H "$JSON" -d @mocks/user-default.json | jq -c '{id, owner_id}'
# Now the same request answers, with X-Trace: none.
curl -si "$DATA/users/42?verbose=true"
# A client that sends the header still gets its own value back.
curl -si "$DATA/users/42?verbose=true" -H 'X-Request-Id: abc-123' | grep X-Trace
#! pause 1
