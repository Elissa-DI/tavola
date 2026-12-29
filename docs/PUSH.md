# Push notifications

The mobile app gets the same news as the in-app inbox, also when it is closed.
Messages go through the Expo push service, which passes them to Apple and Google.

## In short

1. After signing in, the app asks the phone for a push token and registers it.
2. Every in-app notification is also sent to the person's phones.
3. Signing out, or anything else that ends the session, stops it.
4. A guest who ordered from a table can register their phone for that one order.

Sending happens in the background (`internal/service/push_service.go`). An order
only puts the news on a queue, so a slow push service never holds it up.

## Phones (migration 000021)

| Endpoint | Who | Body |
| --- | --- | --- |
| `POST /me/devices` | any signed-in staff member | `{ "token": "ExponentPushToken[...]", "platform": "ios" }` |
| `DELETE /me/devices` | the owner of the phone | `{ "token": "ExponentPushToken[...]" }` |
| `POST /public/venues/{slug}/orders/{token}/devices` | whoever holds the tracking token | as the first one |

- `platform` is `ios` or `android`. Anything that is not an Expo token answers 422.
- A staff phone belongs to the **session** that registered it. A revoked or
  expired session, a suspended or removed person and a closed venue get nothing.
  This is checked just before sending.
- A token has one owner of each kind. When somebody else signs in on the phone it
  becomes theirs. When a guest registers a second order, the phone follows that
  order from then on.
- At most 3 phones follow one order, and 10 requests a minute per order.
- Phones that Expo reports as `DeviceNotRegistered` are deleted.

## What is sent

Title and body of the notification, high priority, and `data` with `kind`,
`notification_id`, `web_link` and, when there is one, `order_id` or `call_id`. `kind` picks the Android channel, and on iOS the
sound file `<channel>.wav`:

| Kind | Channel |
| --- | --- |
| `ticket_assigned` | `deliver` |
| `waiter_call` | `call` |
| `ticket_new` | `kitchen` |
| `ticket_new_bar` | `bar` |
| `ticket_cancelled` | `cancelled` |
| `ticket_unstaffed`, `ticket_waiting`, `waiter_call_waiting`, `payment_due` | `attention` |
| `ticket_preparing` | no push |
| anything else | `update` |

The app creates these channels. Android does not show a message for a channel the
app never created, so add a channel to the app before using it here.

Guests hear when a part of their order is being prepared, is on its way or was
cancelled, on channel `order`, with `data` `{ "kind": "guest_order",
"mobile_link": "tavola://track/{slug}/{token}" }`. One change is one message. It
names dishes, never staff. Orders placed by staff send nothing to guests.

## When it goes wrong

- 429 and 5xx answers are tried again up to three times, each wait longer than
  the one before. Other failures are logged with their reason, never with a token.
- When Expo refuses a whole batch, it is halved and sent again, so one bad token
  cannot silence the others.
- Receipts are read 15 minutes later to find dead phones. They are kept in
  memory, so a restart skips them.
- On shutdown the queue gets 8 seconds to empty. What is left is not sent; it is
  still in the inbox.

## Setup

1. Create the Expo project from the app folder: `bunx eas-cli init`. Give its id to
   the app build as `EAS_PROJECT_ID`.
2. **Android**: create a Firebase project with the app `com.tavola.app`. Put its
   `google-services.json` in the app folder, and upload a service account key with
   `bunx eas-cli credentials` (Android, Google Service Account, FCM V1).
   See <https://docs.expo.dev/push-notifications/fcm-credentials/>.
3. **iOS**: needs a paid Apple Developer account. `bunx eas-cli build` offers to
   create the push key.
   See <https://docs.expo.dev/push-notifications/push-notifications-setup/>.
4. Set `PUSH_ENABLED=true` on the API. Phones that registered while it was off
   are reached from then on.
5. Optional: turn on enhanced push security in the Expo dashboard and set
   `EXPO_ACCESS_TOKEN`. Without it, anybody who learns a token can send to it.

`PUSH_URL` points the API at another server in tests. It must be https in
production.
