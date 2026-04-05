#!/usr/bin/env bash
set -euo pipefail

BASE_URL="${BASE_URL:-http://localhost:8080}"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

request() {
  local name="$1"
  local method="$2"
  local url="$3"
  local body="${4:-}"
  local token="${5:-}"
  local file="$TMP_DIR/response.json"
  local code

  if [[ -n "$body" && -n "$token" ]]; then
    code=$(curl -sS -o "$file" -w "%{http_code}" -X "$method" "$url" \
      -H "Content-Type: application/json" \
      -H "Authorization: Bearer $token" \
      -d "$body")
  elif [[ -n "$body" ]]; then
    code=$(curl -sS -o "$file" -w "%{http_code}" -X "$method" "$url" \
      -H "Content-Type: application/json" \
      -d "$body")
  elif [[ -n "$token" ]]; then
    code=$(curl -sS -o "$file" -w "%{http_code}" -X "$method" "$url" \
      -H "Authorization: Bearer $token")
  else
    code=$(curl -sS -o "$file" -w "%{http_code}" -X "$method" "$url")
  fi

  echo "[$name] HTTP $code"
  cat "$file"
  echo
  echo

  cp "$file" "$TMP_DIR/${name}.json"
}

echo "== Health =="
request root GET "$BASE_URL/"
request info GET "$BASE_URL/_info"

echo "== Login =="
request admin_login POST "$BASE_URL/dummyLogin" '{"role":"admin"}'
request user_login POST "$BASE_URL/dummyLogin" '{"role":"user"}'

ADMIN_TOKEN="$(jq -r '.token' "$TMP_DIR/admin_login.json")"
USER_TOKEN="$(jq -r '.token' "$TMP_DIR/user_login.json")"

echo "== Create room =="
request create_room POST "$BASE_URL/rooms/create" \
  '{"name":"Smoke Room","description":"Manual smoke test","capacity":6}' \
  "$ADMIN_TOKEN"

ROOM_ID="$(jq -r '.room.id' "$TMP_DIR/create_room.json")"

echo "== Create schedule =="
request create_schedule POST "$BASE_URL/rooms/$ROOM_ID/schedule/create" \
  "{\"roomId\":\"$ROOM_ID\",\"daysOfWeek\":[1,2,3,4,5],\"startTime\":\"09:00\",\"endTime\":\"11:00\"}" \
  "$ADMIN_TOKEN"

echo "== List rooms =="
request rooms_list GET "$BASE_URL/rooms/list" "" "$USER_TOKEN"

echo "== List slots =="
request slots_list GET "$BASE_URL/rooms/$ROOM_ID/slots/list?date=2026-04-06" "" "$USER_TOKEN"

SLOT_ID="$(jq -r '.slots[0].id' "$TMP_DIR/slots_list.json")"

echo "== Create booking =="
request create_booking POST "$BASE_URL/bookings/create" \
  "{\"slotId\":\"$SLOT_ID\",\"createConferenceLink\":true}" \
  "$USER_TOKEN"

BOOKING_ID="$(jq -r '.booking.id' "$TMP_DIR/create_booking.json")"

echo "== My bookings =="
request my_bookings GET "$BASE_URL/bookings/my" "" "$USER_TOKEN"

echo "== Admin bookings =="
request all_bookings GET "$BASE_URL/bookings/list?page=1&pageSize=20" "" "$ADMIN_TOKEN"

echo "== Cancel booking =="
request cancel_booking POST "$BASE_URL/bookings/$BOOKING_ID/cancel" "" "$USER_TOKEN"

echo "== Cancel booking again =="
request cancel_booking_again POST "$BASE_URL/bookings/$BOOKING_ID/cancel" "" "$USER_TOKEN"

echo "== Negative checks =="
request invalid_role POST "$BASE_URL/dummyLogin" '{"role":"manager"}'
request rooms_no_auth GET "$BASE_URL/rooms/list"
request room_by_user POST "$BASE_URL/rooms/create" '{"name":"Forbidden room"}' "$USER_TOKEN"
request booking_by_admin POST "$BASE_URL/bookings/create" '{"slotId":"00000000-0000-0000-0000-000000000000"}' "$ADMIN_TOKEN"

echo "Smoke test finished."
