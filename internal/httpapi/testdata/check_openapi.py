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
        check(all(p.get("$ref") in {"#/components/parameters/IfMatch", "#/components/parameters/PreferWait"}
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
    elif status == 200 and path.startswith("/v1/update-agents"):
        check("items" in body, "missing point data")
    elif status == 200 and path == "/v1/topology/servers/{ref}":
        check(body["etag"] == headers["etag"], "secondary server etag")
    elif status == 200 and path == "/v1/devices/move/preview":
        current = body["current"]
        check(body["affected_count"] == current["eligible"], "move scope")
        check(("proposed" in body) == (current["eligible"] == len(current["targets"])), "partial move draft")
    elif status < 400:
        check(body["operation"] and body["outcome"] and body["guarantee"], "incomplete write result")
    else:
        check(body["status"] == status, "incorrect problem status")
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
