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
