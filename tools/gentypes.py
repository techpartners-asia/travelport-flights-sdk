"""Generate Go model structs from the Travelport Flights OpenAPI 3.0 spec.

Usage: python3 tools/gentypes.py openapi/air-v11.37.3.json types_gen.go

Polymorphic base schemas (discriminator "@type", extended via allOf) get the merged
fields of all their subtypes, so decoding a response into the base type keeps every
field. A field whose Go type conflicts between subtypes falls back to json.RawMessage.
"""
import json
import re
import sys

RAW = "json.RawMessage"
# Fields the live API returns but the spec omits (found by TestDevKitPayloads).
_UNDOC = "Not in the spec; returned on OfferTvp offers (seen in DevKit responses)."
MISSING_FIELDS = {"Offer": {
    "FareKey": (RAW, _UNDOC),
    "NetFareInfo": (RAW, _UNDOC),
    "FareBreakdownConstruction": (RAW, _UNDOC),
}}
SCALARS = {"string": "string", "number": "float64", "boolean": "*bool"}


def go_name(name):
    parts = re.split(r"[^0-9A-Za-z]+", name)
    out = "".join(p[:1].upper() + p[1:] for p in parts if p)
    if not out or out[0].isdigit():
        out = "X" + out
    return out


def comment(text, width=110):
    text = " ".join((text or "").split())
    return text[:width].rstrip() + ("..." if len(text) > width else "")


class Gen:
    def __init__(self, spec):
        self.schemas = spec["components"]["schemas"]
        self.extra = {}  # generated inline object types
        self.parents = {n: self.refs_in_allof(s) for n, s in self.schemas.items()}
        self.children = {n: [] for n in self.schemas}
        for n, ps in self.parents.items():
            for p in ps:
                self.children.setdefault(p, []).append(n)
        self._own = {}

    @staticmethod
    def ref_name(ref):
        return ref.rsplit("/", 1)[-1]

    def refs_in_allof(self, s):
        return [self.ref_name(x["$ref"]) for x in s.get("allOf", []) if "$ref" in x]

    def descendants(self, name, seen=None):
        seen = seen if seen is not None else set()
        for c in self.children.get(name, []):
            if c not in seen:
                seen.add(c)
                self.descendants(c, seen)
        return seen

    def own_fields(self, name, seen=None):
        """Fields of a schema including inherited (allOf) ones, as ordered dict json->(goType, doc)."""
        if name in self._own:
            return self._own[name]
        seen = (seen or set()) | {name}
        s = self.schemas[name]
        fields = {}
        for part in s.get("allOf", []):
            if "$ref" in part:
                p = self.ref_name(part["$ref"])
                if p not in seen:
                    fields.update(self.own_fields(p, seen))
            else:
                self.add_props(fields, name, part)
        self.add_props(fields, name, s)
        self._own[name] = fields
        return fields

    def add_props(self, fields, owner, s):
        for pname, p in s.get("properties", {}).items():
            fields[pname] = (self.go_type(p, owner + go_name(pname)), p.get("description"))

    def go_type(self, p, inline_name):
        if "$ref" in p:
            n = self.ref_name(p["$ref"])
            t = self.schemas.get(n, {})
            if self.is_struct(t):
                return "*" + go_name(n)
            return go_name(n)
        if "allOf" in p and len(p["allOf"]) == 1 and "$ref" in p["allOf"][0]:
            return self.go_type(p["allOf"][0], inline_name)
        typ = p.get("type")
        if typ == "array":
            inner = self.go_type(p.get("items", {}), inline_name + "Item")
            return "[]" + inner.lstrip("*")
        if typ == "integer":
            return "int64" if p.get("format") == "int64" else "int"
        if typ in SCALARS:
            return SCALARS[typ]
        if p.get("properties"):
            self.extra[inline_name] = p
            return "*" + inline_name
        if typ == "object" and isinstance(p.get("additionalProperties"), dict):
            return "map[string]" + self.go_type(p["additionalProperties"], inline_name + "Value").lstrip("*")
        return RAW

    def is_struct(self, s):
        return bool(s.get("properties") or s.get("allOf") or s.get("type") == "object")

    def struct_fields(self, name):
        fields = dict(self.own_fields(name))
        fields.update(MISSING_FIELDS.get(name, {}))
        for d in sorted(self.descendants(name)):
            for k, (t, doc) in self.own_fields(d).items():
                if k not in fields:
                    fields[k] = (t, doc)
                elif fields[k][0] != t:
                    fields[k] = (RAW, fields[k][1])
        return fields

    def emit_struct(self, out, tname, fields, doc):
        if "@type" not in fields:  # the API sends/accepts @type on every object, even where the spec omits it
            fields = {"@type": ("string", "Object type discriminator."), **fields}
        out.append("// %s %s" % (tname, comment(doc) or "is generated from the OpenAPI schema."))
        out.append("type %s struct {" % tname)
        used = set()
        for jname, (t, fdoc) in fields.items():
            fname = go_name(jname)
            while fname in used:
                fname += "X"
            used.add(fname)
            if fdoc:
                out.append("\t// %s" % comment(fdoc, 100))
            out.append('\t%s %s `json:"%s,omitempty"`' % (fname, t, jname))
        out.append("}")
        out.append("")

    def render(self, version):
        out = ["// Code generated by tools/gentypes.py from the Travelport Flights OpenAPI %s. DO NOT EDIT." % version,
               "", "package flights", "", 'import "encoding/json"', "",
               "// Ensure encoding/json is referenced even if no field needs RawMessage.",
               "var _ json.RawMessage", ""]
        for name in sorted(self.schemas):
            s = self.schemas[name]
            tname = go_name(name)
            if self.is_struct(s):
                kids = self.descendants(name)
                doc = s.get("description")
                if kids:
                    doc = "(polymorphic: also holds fields of %d subtypes) %s" % (len(kids), doc or "")
                self.emit_struct(out, tname, self.struct_fields(name), doc)
            else:
                base = self.go_type(s, tname + "Value").lstrip("*")
                desc = s.get("description") or ""
                if s.get("enum"):
                    desc = "one of: %s. %s" % (", ".join(map(str, s["enum"][:12])), desc)
                out.append("// %s %s" % (tname, comment(desc) or "is generated from the OpenAPI schema."))
                out.append("type %s %s" % (tname, base))
                out.append("")
        done = set()
        while set(self.extra) - done:
            for iname in sorted(set(self.extra) - done):
                done.add(iname)
                fields = {}
                self.add_props(fields, iname, self.extra[iname])
                self.emit_struct(out, iname, fields, self.extra[iname].get("description"))
        return "\n".join(out)


def main():
    spec = json.load(open(sys.argv[1], encoding="utf-8"))
    code = Gen(spec).render(spec["info"]["version"])
    with open(sys.argv[2], "w", encoding="utf-8") as f:
        f.write(code)


if __name__ == "__main__":
    main()
