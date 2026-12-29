"""Validate the checked-in OpenAPI contract and Go handler fixtures offline."""

import json
import sys
from pathlib import Path

import yaml
from jsonschema import Draft202012Validator
from openapi_spec_validator import validate


class ContractLoader(yaml.SafeLoader):
    def construct_mapping(self, node, deep=False):
        result = super().construct_mapping(node, deep)
        if len(result) != len(node.value):
            raise ValueError(f"duplicate mapping key near {node.start_mark}")
        if "$ref" in result and not result["$ref"].startswith("#/components/"):
            raise ValueError("the contract must use local component references")
        return result


spec = yaml.load(Path(sys.argv[1]).read_text(encoding="utf-8"), Loader=ContractLoader)
validate(spec)
suite = json.load(sys.stdin)


def resolve(node):
    if "$ref" not in node:
        return node
    target = spec
    for part in node["$ref"].split("/")[1:]:
        target = target[part]
    return target


def validator(schema):
    # Resolve all local JSON Schema pointers in the original document.
    return Draft202012Validator({"components": spec["components"], "allOf": [schema]})


def check(condition, message):
    if not condition:
        raise ValueError(message)


schemas = spec["components"]["schemas"]


def operation_schema(path, method, status="200"):
    response = resolve(spec["paths"][path][method.lower()]["responses"][status])
    return response["content"]["application/json"]["schema"]


def request_schema(path, method):
    return spec["paths"][path][method.lower()]["requestBody"]["content"]["application/json"]["schema"]


def schema_ref_name(node):
    ref = node.get("$ref", "")
    prefix = "#/components/schemas/"
    return ref[len(prefix) :] if ref.startswith(prefix) else None


# Keep the newly exercised read and conditional-write surfaces independent of
# the broad legacy native operation schemas.
check("TaskSummaryRead" in schemas, "missing TaskSummaryRead")
task_summary = schemas["TaskSummaryRead"]
check(
    set(task_summary["required"]) == {"ID", "Name", "DisplayName", "ProductName", "Version", "CreationDate", "Raw", "etag"},
    "task summary field names and etag",
)
check(task_summary["additionalProperties"] is False, "task summary must reject mis-cased fields")
check(schema_ref_name(operation_schema("/v1/tasks/{ref}", "get")) == "TaskSummaryRead", "task detail schema")
check(schema_ref_name(operation_schema("/v1/tasks/{ref}/stats", "get")) == "TaskStatisticsRead", "task statistics schema")
check(schema_ref_name(operation_schema("/v1/tasks/{ref}/stats2", "get")) == "TaskStatisticsRead", "extended task statistics schema")
task_stats = schemas["TaskStatisticsRead"]
expected_counters = {"NotDistributed", "Running", "Succeeded", "Warning", "Failed", "Scheduled", "Paused", "NeedReboot", "CompletedPercent"}
check(expected_counters <= set(task_stats["required"]), "task counter fields")
check(set(task_stats["properties"]["available_counters"]["items"]["enum"]) == expected_counters, "available counter names")
for nullable_field in ("VirtualProgress", "ErrorReasons"):
    nullable = task_stats["properties"][nullable_field]
    variants = nullable.get("anyOf", [])
    check("null" in nullable.get("type", []) or any(v.get("type") == "null" for v in variants),
          f"{nullable_field} may be null")
check(schema_ref_name(operation_schema("/v1/tasks/{ref}/group", "get")) == "TaskGroupRead", "task group schema")

device_tasks = schemas["DeviceTaskList"]
check(device_tasks["additionalProperties"] is False and set(device_tasks["required"]) == {"items", "refs"}, "device task list fields")
check(device_tasks["properties"]["items"]["items"].get("type") == "string", "native task IDs remain strings")
check(schema_ref_name(device_tasks["properties"]["refs"]["items"]) == "TaskRef", "device task refs")

device_tags_path = spec["paths"]["/v1/devices/{ref}/tags"]
check(schema_ref_name(operation_schema("/v1/devices/{ref}/tags", "get")) == "DeviceTagsState", "device tags state schema")
check(schema_ref_name(request_schema("/v1/devices/{ref}/tags", "patch")) == "SetDeviceTagRequest", "device tag request schema")
check(schema_ref_name(operation_schema("/v1/devices/{ref}/tags", "patch")) == "SetDeviceTagOutcome", "device tag outcome schema")
check(schema_ref_name(request_schema("/v1/devices/{ref}/tags/preview", "patch")) == "SetDeviceTagRequest", "device tag preview request")
check(schema_ref_name(operation_schema("/v1/devices/{ref}/tags/preview", "patch")) == "DeviceTagPreview", "device tag preview schema")
for method in ("get", "patch"):
    etag = resolve(device_tags_path[method]["responses"]["200"]["headers"]["ETag"])
    check(etag["required"] is True, f"device tags {method} ETag header")
check(any(p.get("$ref") == "#/components/parameters/IfMatchRequired" for p in device_tags_path["patch"]["parameters"]), "device tag required If-Match")
check({"412", "428"} <= device_tags_path["patch"]["responses"].keys(), "device tag precondition responses")

tag_list_schema = operation_schema("/v1/tags", "get")
check(schema_ref_name(tag_list_schema) == "TagList", "tag list schema")
check(schemas["TagList"]["type"] == "object" and schemas["TagList"]["required"] == ["items"], "tag list envelope")
check(schemas["TagList"]["properties"]["items"] == {"type": "array", "items": {"type": "string"}}, "tag list values")
move_rule_schema = schemas["MoveRuleList"]
check(move_rule_schema["type"] == "object" and move_rule_schema["required"] == ["items"], "move rule list envelope")
check(move_rule_schema["properties"]["items"]["type"] == "array"
      and schema_ref_name(move_rule_schema["properties"]["items"]["items"]) == "MoveRuleItem", "move rule list values")
check("ID" in schemas["MoveRuleItem"]["properties"] and "Name" in schemas["MoveRuleItem"]["properties"], "move rule field names")

task_control_previews = ("suspend", "resume", "cancel")
for action in task_control_previews:
    path = f"/v1/tasks/{{ref}}/{action}/preview"
    request = spec["paths"][path]["post"]["requestBody"]
    check(request.get("required") is False, f"{action} preview accepts no body")
    check(schema_ref_name(request["content"]["application/json"]["schema"]) == "EmptyRequest", f"{action} preview accepts empty JSON")
    check(schema_ref_name(operation_schema(path, "post")) == "Preview", f"{action} preview response")

    write_path = f"/v1/tasks/{{ref}}/{action}"
    write_ref = next(p for p in spec["paths"][write_path]["parameters"] if p.get("name") == "ref" and p.get("in") == "path")
    check(schema_ref_name(write_ref["schema"]) == "TaskRef", f"{action} path ref must use TaskRef")
    write_params = [p.get("$ref") for p in spec["paths"][write_path]["post"].get("parameters", [])]
    check("#/components/parameters/IfMatchRequired" in write_params, f"{action} requires IfMatchRequired")
    check("#/components/parameters/IfMatch" not in write_params, f"{action} must not use optional IfMatch")
    check(schema_ref_name(operation_schema(write_path, "post")) == "TaskControlOutcome", f"{action} outcome schema")

task_run_params = [p.get("$ref") for p in spec["paths"]["/v1/tasks/{ref}/run"]["post"].get("parameters", [])]
check("#/components/parameters/IfMatch" in task_run_params, "run keeps optional IfMatch")
check("#/components/parameters/IfMatchRequired" not in task_run_params, "run stays separate from IfMatchRequired")

required_new_routes = {
    "/v1/groups/{ref}/policy-assignments",
    "/v1/groups/{ref}/policy-assignments/effective",
    "/v1/packages/{ref}/deployment",
    "/v1/policies/{ref}/profile-summaries",
    "/v1/tasks/{ref}/deployment",
    "/v1/tasks/{ref}/deployment/run",
    "/v1/tasks/{ref}/deployment/run/preview",
    "/v1/deployments/install",
    "/v1/deployments/install/preview",
}
check(required_new_routes <= set(spec["paths"]), "missing administration workflow paths")
for path in ("/v1/groups/{ref}/policy-assignments", "/v1/groups/{ref}/policy-assignments/effective"):
    check(schema_ref_name(operation_schema(path, "get")) == "PolicyAssignmentList", f"{path} response")
check(schema_ref_name(operation_schema("/v1/policies/{ref}/profile-summaries", "get")) == "PolicyProfileSummaryList",
      "policy profile summaries response")
check(schema_ref_name(operation_schema("/v1/packages/{ref}/deployment", "get")) == "DeploymentPackage",
      "deployment package response")
check(schema_ref_name(operation_schema("/v1/tasks/{ref}/deployment", "get")) == "TaskDeployment",
      "task deployment response")
check(schema_ref_name(operation_schema("/v1/tasks/{ref}/deployment/run/preview", "post")) == "DeploymentRunPreview",
      "deployment run preview response")
check(schema_ref_name(request_schema("/v1/tasks/{ref}/deployment/run/preview", "post")) == "DeploymentRunInput",
      "deployment run preview request")
run_path = spec["paths"]["/v1/tasks/{ref}/deployment/run"]["post"]
check(schema_ref_name(request_schema("/v1/tasks/{ref}/deployment/run", "post")) == "DeploymentRunInput",
      "deployment run request")
check(any(p.get("$ref") == "#/components/parameters/IfMatchRequired" for p in run_path["parameters"]),
      "deployment run required If-Match")
check(schema_ref_name(operation_schema("/v1/deployments/install/preview", "post")) == "ManualInstallationPreview",
      "manual installation preview response")
check(schema_ref_name(request_schema("/v1/deployments/install", "post")) == "ManualInstallationInput",
      "manual installation request")
check(schema_ref_name(operation_schema("/v1/deployments/install", "post", "201")) == "ManualInstallationCreated",
      "manual installation created response")
manual_created = schemas["ManualInstallationCreated"]
check(
    set(manual_created["required"]) == {
        "ref", "state", "schedule", "start_requested", "execution_history",
        "operation", "outcome", "guarantee", "race",
    },
    "manual installation created required fields",
)
check(
    manual_created["properties"]["state"]["enum"] == [
        "created_not_started", "created_with_past_execution", "created_history_unknown",
    ],
    "manual installation created state enum",
)
check(manual_created["properties"]["schedule"]["const"] == "manual", "manual installation created schedule const")
check(
    manual_created["properties"]["start_requested"] == {"type": "boolean", "const": False},
    "manual installation created start_requested const",
)
check(
    manual_created["properties"]["execution_history"]["enum"] == ["none_observed", "observed", "unknown"],
    "manual installation created execution_history enum",
)
manual_created_histories = {
    case["Body"]["execution_history"]
    for case in suite["Examples"]
    if case["Method"] == "POST" and case["Path"] == "/v1/deployments/install" and case["Status"] == 201
}
check(
    manual_created_histories == {"none_observed", "observed", "unknown"},
    f"missing manual installation receipt contract examples: {manual_created_histories}",
)
check(schemas["DeploymentAssignment"]["properties"]["coverage"]["enum"] ==
      ["current_account", "exact", "truncated", "unknown"], "deployment assignment coverage values")
check(schemas["DeploymentSchedule"]["properties"]["event_mode"]["enum"] ==
      ["none", "event", "unavailable", "unknown"], "deployment event mode values")
check(schemas["DeploymentReboot"]["properties"]["task_policy"]["enum"] ==
      ["immediate", "prompt", "forced", "none", "unknown"], "deployment reboot policy values")
check(set(schemas["DeploymentTaskStatus"]["properties"]["available_counters"]["items"]["enum"]) == expected_counters,
      "deployment available task counters")
children = spec["paths"]["/v1/groups/{ref}/children"]["get"]
children_params = {p["name"]: p for p in children["parameters"] if p.get("in") == "query"}
check(set(children_params) == {"limit", "offset"}, "group children page parameters")
check(children_params["limit"]["schema"]["minimum"] == 1 and children_params["limit"]["schema"]["maximum"] == 100,
      "group children limit bounds")
check(children_params["offset"]["schema"]["minimum"] == 0 and children_params["offset"]["schema"]["maximum"] == 99999,
      "group children offset bounds")

check(schema_ref_name(operation_schema("/v1/packages/{ref}", "get")) == "PackageInfoRead", "package info schema")
check("etag" in schemas["PackageInfoRead"]["required"], "package info etag")
check(schema_ref_name(operation_schema("/v1/packages/{ref}/info2", "get")) == "PackageInfo2Read", "package info2 schema")
check(schema_ref_name(operation_schema("/v1/packages/{ref}/reboot-options", "get")) == "PackageRebootOptions", "package reboot options schema")
check(schema_ref_name(operation_schema("/v1/policies/{ref}", "get")) == "PolicyRead", "policy detail schema")
check({"ID", "DisplayName", "Product", "Version", "GroupID", "HasGroupID", "Created", "Modified", "Active", "HasActive", "Raw", "etag"} <= set(schemas["PolicyRead"]["properties"]), "policy field names")

license_path = spec["paths"]["/v1/licenses/search"]["post"]
license_request = schemas["LicenseSearchRequest"]
check(schema_ref_name(request_schema("/v1/licenses/search", "post")) == "LicenseSearchRequest", "license search request schema")
check(schema_ref_name(operation_schema("/v1/licenses/search", "post")) == "LicenseSearchPage", "license search response schema")
check(validator(license_request).is_valid({"view": "hosts", "license_ref": "key_1_opaque", "limit": 10}), "license hosts request")
check(not validator(license_request).is_valid({"license_ref": "key_1_opaque"}), "license_ref requires hosts view")
check(not validator(license_request).is_valid({"view": "hosts"}), "hosts view requires license_ref")
license_host = schemas["LicenseHostObservation"]
check({"record_ref", "group_ref"} <= set(license_host["required"]), "license host refs")
check({"current", "display_name", "expiration", "group_name", "group_ref", "installed_at", "pending_subscription", "product", "record_ref", "version"} <= set(license_host["properties"]), "license host fields")
check(not ({"host_id", "group_id", "serial", "serial_number", "activation_code", "key_data"} & set(license_host["properties"])), "license host response excludes native and key identifiers")
license_examples = [case for case in suite["Examples"] if case["Path"] == "/v1/licenses/search" and case["Status"] == 200]
normal_license_items = [case["Body"]["items"][0] for case in license_examples
                        if "view" not in case["Request"] and case["Body"].get("items")]
check(any(item.get("subscription") is False and "subscription_end" not in item
          for item in normal_license_items), "non-subscription defaults are omitted")
check(any(item.get("subscription") is True and item.get("subscription_end_type") == 2
          and item.get("subscription_state") == 0 and "subscription_end" in item
          for item in normal_license_items), "limited active subscription end is retained")
check(any(item.get("subscription_end_type") == 1 and "subscription_end" not in item
          for item in normal_license_items), "unlimited subscription end is omitted")
check(any(item.get("subscription_end_type") == 0 and "subscription_end" not in item
          for item in normal_license_items), "undefined subscription end is omitted")
check(any(item.get("subscription_state") == 1 and "subscription_end" not in item
          for item in normal_license_items), "paused subscription end is omitted")
check("synthetic-serial-fixture" not in json.dumps(license_examples), "license selector exposes serial data")

preview_sample = {"operation": "example", "would_be_allowed": False, "blast_radius": "target", "proposed": {"display_name": "Desk"}}
check(validator(schemas["Preview"]).is_valid(preview_sample), "a denied preview may include proposed")

remove_host = spec["paths"]["/v1/devices/{ref}/host"]["delete"]
check(schema_ref_name(request_schema("/v1/devices/{ref}/host", "delete")) == "RemoveHostRequest", "remove host request schema")
check(schema_ref_name(operation_schema("/v1/devices/{ref}/host", "delete")) == "RemoveHostOutcome", "remove host outcome schema")
check(any(p.get("$ref") == "#/components/parameters/IfMatchRequired" for p in remove_host["parameters"]), "remove host required If-Match")
check(resolve(spec["components"]["parameters"]["IfMatchRequired"])["required"] is True, "If-Match required parameter")
check({"412", "428"} <= remove_host["responses"].keys(), "remove host precondition responses")
remove_ref = next(p for p in spec["paths"]["/v1/devices/{ref}/host"]["parameters"] if p.get("in") == "path")
check(schema_ref_name(remove_ref["schema"]) == "DeviceRef", "remove host device ref")
check(schemas["RemoveHostRequest"]["required"] == ["host_name"], "remove host requires host_name")

device_fields = schemas["DeviceFields"]
check(device_fields["maxItems"] == 16 and {"os_version", "info_updated_at"} <= set(device_fields["items"]["enum"]), "OS device field selection")
device_schema = schemas["Device"]
check({"os_version", "info_updated_at"} <= set(device_schema["properties"]), "OS detail fields")
check({"os_version", "info_updated_at"} <= {field for choice in device_schema["anyOf"] for field in choice.get("required", [])}, "OS detail projection alternatives")
issue_fields = set(device_schema["properties"]["issues"]["items"]["properties"]["field"]["enum"])
check({"os_version", "info_updated_at"} <= issue_fields and device_schema["properties"]["issues"]["maxItems"] == 16, "OS field issues")
filter_fields = set(schemas["DeviceFilter"]["properties"]["field"]["enum"])
check(not ({"os_version", "info_updated_at"} & filter_fields), "OS metadata is selectable but not filterable")

manifest_path = Path(sys.argv[1]).with_name("coverage-manifest.json")
manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
manifest_methods = {row["qualified_name"]: row for row in manifest["methods"]}
for method in ("HostGroup.GetHostInfo", "HostTagsApi.GetHostTags", "ListTags.GetAllTags", "ListTags.SetTags"):
    row = manifest_methods[method]
    check("devices.tags.set" in row["descriptor_ids"], f"coverage mapping for {method}")
task_group_calls = {
    "tasks.get", "tasks.stats.get", "tasks.stats2.get", "tasks.results.list", "tasks.events.list", "tasks.group.get"
}
check(task_group_calls <= set(manifest_methods["Tasks.GetTaskGroup"]["descriptor_ids"]), "task group access recheck mapping")

methods = {"get", "post", "put", "patch", "delete", "head", "options", "trace"}
operations = {
    f"{method.upper()} {path}": op["operationId"]
    for path, item in spec["paths"].items()
    for method, op in item.items()
    if method in methods
}
check(operations == suite["Operations"], f"OpenAPI {operations} != router {suite['Operations']}")
check(spec["security"] == [{"OperatorToken": []}], "operator authentication required")
auth = spec["components"]["securitySchemes"]["OperatorToken"]
check((auth["type"], auth["scheme"]) == ("http", "bearer"), "expected HTTP Bearer")
observed_statuses = {str(case["Status"]) for case in suite["Examples"]}
advertised_statuses = set()
for key in operations:
    method, path = key.split()
    op = spec["paths"][path][method.lower()]
    check("security" not in op, f"unexpected overrides on {key}")
    success = {"200", "201", "202"} & op["responses"].keys()
    check(len(success) == 1, f"missing or ambiguous success status on {key}")
    expected = {"401", "403", "404", "405", "422", "429", "500", "502", "503", "504"}
    if key in suite["Writes"]:
        expected |= {"400", "409"}
        if suite["Writes"][key]:
            expected |= {"412", "428"}
    else:
        expected.add("200")
    if path == "/v1/devices/fields":
        expected -= {"404", "429", "500", "502"}
        params = {p["name"]: p["schema"] for p in op["parameters"] if p["in"] == "query"}
        check(set(params) == {"name", "use", "include"} and len(op["parameters"]) == 3, "discovery parameters")
        check(params["name"] == {"type": "string", "minLength": 1, "maxLength": 64}, "name bounds")
        check(set(params["use"]["enum"]) == {"select", "filter", "sort"}, "field uses")
    elif path.startswith("/v1/server/cert-pool/") and method == "GET":
        params = {p["name"]: p for p in op["parameters"]}
        check(set(params) == {"nFunction", "nVServerId"} and params["nFunction"]["required"]
              and params["nFunction"]["schema"]["enum"] == [1, 2, 3, 4, 5]
              and params["nVServerId"]["schema"]["default"] == -1, "certificate selectors")
    elif path == "/v1/devices/{ref}/products":
        check({p["name"] for p in op["parameters"]} == {"view", "limit", "offset"}, "product selectors")
    elif method == "GET" and path == "/v1/groups/{ref}/children":
        params = {p["name"]: p for p in op["parameters"]}
        check(set(params) == {"limit", "offset"}, "group children selectors")
        check(params["limit"]["schema"]["minimum"] == 1 and params["limit"]["schema"]["maximum"] == 100,
              "group children limit bounds")
        check(params["offset"]["schema"]["minimum"] == 0 and params["offset"]["schema"]["maximum"] == 99999,
              "group children offset bounds")
    elif method == "GET" and path == "/v1/policies/{ref}/profile-summaries":
        params = {p["name"]: p for p in op["parameters"]}
        check(set(params) == {"revision"} and params["revision"]["schema"]["minimum"] == 0,
              "profile summary revision selector")
    elif method == "GET" and path == "/v1/policies/{ref}/contents":
        params = {p["name"]: p for p in op["parameters"]}
        check(set(params) == {"revision", "view"} and params["revision"]["schema"]["minimum"] == 0,
              "policy contents selectors")
        check(params["view"]["schema"]["enum"] == ["network-agent-reporting-period"], "policy contents view")
    elif method == "GET" and path in ("/v1/policies/{ref}/profiles/{name}", "/v1/policies/{ref}/profiles/{name}/settings"):
        params = {p["name"]: p for p in op["parameters"]}
        check(set(params) == {"revision", "view"} and params["revision"]["schema"]["minimum"] == 0,
              "policy profile selectors")
    elif method == "GET" and path == "/v1/policies/{ref}/effective-contents":
        params = {p["name"]: p for p in op["parameters"]}
        check(set(params) == {"device_ref", "host_id", "view"}, "effective policy selectors")
        check(schema_ref_name(params["device_ref"]["schema"]) == "DeviceRef", "effective policy device reference")
    elif path in ("/v1/licenses/limited-mode", "/v1/licenses/total-count", "/v1/licenses/free-count"):
        param, = op["parameters"]
        check(param["in"] == "query" and param["name"] == "functionality"
              and param["schema"] == {"type": "integer", "enum": [1, 2, 4, 5], "default": 1}, "functionality")
    elif method == "GET" and path in ("/v1/topology/servers", "/v1/topology/vservers", "/v1/topology/vservers/{ref}/stats"):
        param, = op["parameters"]
        names = {"/v1/topology/servers": "group_id", "/v1/topology/vservers": "parent_group_id",
                 "/v1/topology/vservers/{ref}/stats": "max_agent_inactivity_days"}
        check(param["in"] == "query" and param["name"] == names[path] and param["schema"]["type"] == "integer",
              "server scope parameter")
    elif path in ("/v1/queries/ids", "/v1/queries/by-type"):
        param, = op["parameters"]
        check(param["in"] == "query" and param["name"] == "type" and param["required"]
              and param["schema"] == {"type": "integer", "enum": [0, 1, 2]}, "stored query type")
    elif path == "/v1/devices/{ref}":
        check([p for p in op["parameters"] if p.get("in") == "path"] == [{"name": "ref", "in": "path", "required": True,
                                    "schema": {"$ref": "#/components/schemas/DeviceRef"}}], "detail path")
        query = [p for p in op["parameters"] if p.get("in") == "query"]
        if method == "GET":
            check(len(query) == 1 and query[0]["name"] == "fields" and query[0]["explode"] is False
                  and query[0]["schema"]["uniqueItems"], "detail fields")
        else:
            check(not query, "unexpected device mutation query")
    else:
        check(all(p.get("$ref") in {"#/components/parameters/IfMatch", "#/components/parameters/IfMatchRequired", "#/components/parameters/PreferWait"}
                  for p in op.get("parameters", [])), f"unexpected parameters on {key}")
    if method == "POST":
        expected |= {"413", "415"}
    check(expected <= op["responses"].keys(), f"{key} missing {expected - op['responses'].keys()}")
    advertised_statuses.update(op["responses"].keys() - {"default"})
    for status, entry in op["responses"].items():
        response = resolve(entry)
        for header in ("X-Request-ID", "Cache-Control"):
            check(resolve(response["headers"][header])["required"], f"{key} {status} {header}")

check(observed_statuses == advertised_statuses,
      f"missing handler fixtures for {advertised_statuses - observed_statuses}")

for schema in spec["components"]["schemas"].values():
    for value in schema.get("examples", []):
        validator(schema).validate(value)

search = spec["components"]["schemas"]["Search"]
check(search["properties"]["fields"]["default"] == ["display_name", "fqdn", "status", "last_seen"], "projection default")
check(search["properties"]["limit"]["default"] == 50, "limit default")
for case in suite["Examples"]:
    path, status = case["Path"], case["Status"]
    method = case["Method"]
    op = spec["paths"][path][method.lower()]
    if "Request" in case:
        schema = op["requestBody"]["content"]["application/json"]["schema"]
        check(validator(schema).is_valid(case["Request"]) == (status != 422),
              f"request schema disagrees with {path} HTTP {status}")
    response = resolve(op["responses"][str(status)])
    headers = {k.lower(): values[0] for k, values in case["Headers"].items()}
    for name, entry in response["headers"].items():
        rule = resolve(entry)
        value = headers.get(name.lower())
        if value is not None or rule.get("required"):
            if rule["schema"].get("type") == "integer":
                value = int(value)
            validator(rule["schema"]).validate(value)
    media = headers["content-type"]
    body = case["Body"]
    validator(response["content"][media]["schema"]).validate(body)
    if status == 200 and path == "/v1/devices/fields":
        literal = spec["components"]["schemas"]["DeviceFilter"]["properties"]["value"]
        for field in body["items"]:
            if "constraints" in field:
                check(field["constraints"] == {k: literal[k] for k in ("minLength", "maxLength", "pattern")},
                      "discovery and search literal constraints differ")
    if status == 200 and path == "/v1/devices/{ref}":
        check(body["ref"].startswith("dev_1_"), "detail reference")
    elif status == 200 and path in {"/v1/devices/fields", "/v1/groups/roots", "/v1/devices/search", "/v1/tasks/search",
                                      "/v1/tasks/{ref}/results", "/v1/tasks/{ref}/history",
                                      "/v1/devices/{ref}/task-history", "/v1/inventory/software/search",
                                      "/v1/devices/{ref}/software", "/v1/licenses/search", "/v1/device-users/search"}:
        check(body["returned"] == len(body["items"]), "incorrect returned count")
    elif status == 200 and path == "/v1/devices/{ref}/products":
        check("items" in body, "missing products")
    elif status == 200 and method == "GET" and path in {
        "/v1/devices/{ref}/tasks",
        "/v1/devices/{ref}/tags",
        "/v1/tags",
        "/v1/move-rules",
        "/v1/groups/{ref}/policy-assignments",
        "/v1/groups/{ref}/policy-assignments/effective",
        "/v1/policies/{ref}/profile-summaries",
    }:
        check("items" in body, f"missing items for {path}")
    elif status == 200 and path == "/v1/groups/{ref}/children":
        check("items" in body and "offset" in body and "has_more" in body, "incomplete group children page")
    elif status == 200 and path.startswith("/v1/update-agents"):
        check("items" in body, "missing point data")
    elif status == 200 and path == "/v1/topology/servers/{ref}":
        check(body["etag"] == headers["etag"], "secondary server etag")
    elif status == 200 and path == "/v1/devices/move/preview":
        current = body["current"]
        check(body["affected_count"] == current["eligible"], "move scope")
        check(("proposed" in body) == (current["eligible"] == len(current["targets"])), "partial move draft")
    elif status < 400 and f"{method} {path}" in suite["Writes"] and not operations[f"{method} {path}"].startswith("preview"):
        check(body["operation"] and body["outcome"] and body["guarantee"], "incomplete write result")
    elif status < 400:
        pass
    else:
        check("status" in body and body["status"] == status,
              f"incorrect problem status for {method} {path} HTTP {status}: {body}")
        check(body["type"] == "urn:ksc-api-adapter:problem:" + body["code"], "incorrect problem type")
        check(body["request_id"] == headers["x-request-id"], "incorrect request ID")
    if status == 405:
        check(headers["allow"] == method, "incorrect Allow header")
    for diagnostic in body.get("warnings", []) + ([body["error"]] if "error" in body else []):
        check(diagnostic["request_id"] == headers["x-request-id"], "incorrect diagnostic ID")


# Verify that loosening an invariant cannot silently pass positive examples.
def reject(schema_name, value, reason):
    schema = spec["components"]["schemas"][schema_name]
    check(not validator(schema).is_valid(value), f"{schema_name} accepted {reason}")


pages = {case["Body"]["coverage"]: case["Body"] for case in suite["Examples"]
         if case["Path"] == "/v1/devices/search" and case["Status"] == 200}
check(set(pages) == {"complete", "truncated", "partial", "unknown"}, "missing coverage case")
partial = pages["partial"]
reject("DevicePage", {k: v for k, v in partial.items() if k != "error"}, "partial without error")
reject("DevicePage", dict(partial, error=dict(partial["error"], status=503)), "embedded HTTP status")
reject("DevicePage", dict(pages["truncated"], has_more=False), "contradictory truncation")
reject("DevicePage", dict(pages["unknown"], has_more=False), "unsupported exhaustion claim")
reject("DevicePage", dict(pages["complete"], error=partial["error"]), "complete with error")
reject("DevicePage", dict(pages["complete"], warnings=[dict(partial["error"], status=503)]),
       "warning with HTTP status")
reject("Device", {"origin": "standalone", "unresolved": "identity_unresolved",
                  "status": {"state": "unknown"}}, "unknown status without a code")
row = pages["truncated"]["items"][0]
issue = {"field": "display_name", "reason": "unknown"}
reject("Device", dict(row, issues=[issue]), "issue for a returned field")
reject("Device", dict(row, unresolved="identity_unresolved"), "conflicting identity evidence")
missing = {k: v for k, v in row.items() if k != "display_name"}
reject("Device", missing, "omitted field without a diagnostic")
reject("Device", dict(missing, issues=[issue, issue]), "duplicate field issues")
roots = next(case["Body"] for case in suite["Examples"]
             if case["Path"] == "/v1/groups/roots" and case["Status"] == 200)
reject("RootPage", dict(roots, items=roots["items"][::-1]), "reversed root roles")
fields_page = next(case["Body"] for case in suite["Examples"]
                   if case["Path"] == "/v1/devices/fields" and case["Status"] == 200)
reject("FieldPage", dict(fields_page, extra=True), "unexpected property on FieldPage")
field_item = dict(fields_page["items"][0], extra=True)
reject("FieldPage", dict(fields_page, items=[field_item]), "unexpected property on field item")
