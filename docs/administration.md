# Administration client workflows

Use the configured operator token over verified HTTPS. Every path below is relative to `/v1`. The [OpenAPI document](openapi.yaml) describes the input and result types. Keep references within the authorized client. A reference can contain readable inventory identifiers. It does not grant access.

## Follow an existing object

| Start with | What to use next |
|---|---|
| `GET queries/by-type?type=1` | Read a computer selection at `GET queries/{ref}`. Type 2 selects events. Specify exactly one type |
| `GET groups/{ref}/policies` or `GET groups/{ref}/policies/effective` | Pass the item's policy reference to `GET policies/{ref}`. Check each presence flag before interpreting a false value. Neither list proves application on a device |
| `GET packages` or `GET packages/v2` | Use the item reference at `GET packages/{ref}` |
| `GET topology/servers` or `GET topology/vservers` | Use the reference with the matching detail route. Discovering a server does not switch the scope of device queries |
| `GET devices/{ref}/tasks` | The existing ID array is preserved in `items`. For position i, use `refs[i]` with `GET tasks/{ref}` or `GET tasks/{ref}/stats` |
| `POST tasks/resolve` with a known `prts_task_id` | Use the returned `ref` for the group task. A storage ID is not a universal lookup key |

A list can omit a reference if KSC supplied no usable identifier. Use the complete `ref` as returned, including its type prefix. A numeric ID cannot replace it. On a 404, refresh the list with the same operator. The object may have changed or become inaccessible. Never infer absence from a denial.

## Read certificate dates

Use `GET server/cert-pool/metadata?nFunction=4` for the issuer and UTC validity period. An observed certificate describes one pool function. The dates do not establish trust or identify the certificate a remote peer currently serves. If KSC returns no certificate, the state is `unknown`. Malformed public material results in a sanitized upstream error.

The [KSC pool functions](https://support.kaspersky.com/help/KSC/17/KSCAPI/a00487.html) cover iOS MDM profile signing (1), standalone package signing (2), WAT JWS encryption (3), WAT JWS signing (4) and SMTP authorization (5). Optional `nVServerId` selects the current server (-1 by default), the primary (0), or a permitted virtual server. The same numeric query parameters work on `get_certificate_info` and `details/get_certificate_info_details` under `server/cert-pool/`. Do not send a request body with query parameters.
