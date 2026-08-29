"""Render a reader-friendly report of a compiled planner-only plan.

Usage: python tools/plan_report.py <run-root>/codeflux.sqlite3 <out.txt> [title]

Reads the newest planning_frontier_compilations row and renders every
authoritative section without truncation: an audit report that cuts a
decision mid-sentence is not a record of the decision (rung 37 operator
critique, 2026-08-28). Verification oracles are rendered as their property
matrix -- strategy, oracle class, polarity, bound behavior units, and the
semantic relations they attest -- not merely their names.
"""

import json
import subprocess
import sys
from pathlib import Path

DBQ = str(Path(__file__).resolve().parent.parent / ".artifacts" / "bin" / "dbq.exe")


def q(db_path, sql):
    # dbq emits UTF-8; text=True alone decodes with the Windows locale
    # codepage and mangles em-dashes into mojibake (critique #1, P2-10).
    out = subprocess.run(
        [DBQ, db_path, sql],
        capture_output=True, text=True, encoding="utf-8", errors="replace")
    return out.stdout.strip().splitlines()[1:]


def wrap(prefix, text, width=96):
    words = str(text).split()
    lines, current = [], ""
    for word in words:
        candidate = (current + " " + word).strip()
        if len(candidate) > width and current:
            lines.append(current)
            current = word
        else:
            current = candidate
    if current:
        lines.append(current)
    return [prefix + lines[0]] + [(" " * len(prefix)) + line for line in lines[1:]] if lines else []


def main():
    db_path, out_path = sys.argv[1], sys.argv[2]
    title = sys.argv[3] if len(sys.argv) > 3 else "COMPILED PLAN"

    # dbq truncates long cells for display, so the payload is read through
    # a length-chunked reassembly.
    total = int(q(db_path, "SELECT length(compiled_plan_redacted_json) FROM planning_frontier_compilations ORDER BY frontier_revision DESC LIMIT 1")[0])
    chunks = []
    offset = 1
    while offset <= total:
        rows = q(db_path, "SELECT substr(compiled_plan_redacted_json,%d,120) FROM planning_frontier_compilations ORDER BY frontier_revision DESC LIMIT 1" % offset)
        chunks.append(rows[0] if rows else "")
        offset += 120
    plan = json.loads("".join(chunks))

    impl = plan["implementation"]
    spec = impl["interfaces"][0]["specification"]
    lines = []
    add = lines.append

    add("CODEFLUX CASCADED PLANNER - " + title)
    add("Reader-friendly compiled-plan report")
    add("")
    add("OUTCOME")
    add("=======")
    add("")
    add("Compiled graph revision: %d" % plan["graph_revision"])
    add("Plan SHA-256:            %s" % plan["plan_sha256"])
    add("Compile policy:          %s" % plan["compile_policy_id"])
    usage_rows = q(db_path, "SELECT usage_redacted_json FROM planning_phase_turns WHERE usage_redacted_json IS NOT NULL")
    tin = tout = calls = 0
    for row in usage_rows:
        try:
            u = json.loads(row)
            tin += u.get("InputTokens", 0)
            tout += u.get("OutputTokens", 0)
            calls += 1
        except Exception:
            pass
    add("Provider usage:          %d planning calls; %s input, %s output tokens" % (calls, format(tin, ","), format(tout, ",")))
    add("")

    for surface in spec.get("Surfaces") or []:
        add("INTERFACE SURFACE %s (kind %s)" % (surface["ID"], surface["Kind"]))
        add("=" * 40)
        add("")
        for inp in surface.get("Inputs") or []:
            add("  input  %-26s %-8s domain=%-13s cardinality=%s" % (inp["ID"], inp.get("Transport", ""), inp.get("Domain", ""), inp.get("Cardinality", "")))
            if inp.get("Literal"):
                add("         literal sentinel: %r" % inp["Literal"])
        for grammar in surface.get("Grammars") or []:
            for seg in grammar.get("Segments") or []:
                add("  seg %d  %-26s inputs=%s occurrence=%s termination=%s" % (seg.get("Order", 0), seg.get("ID", ""), ",".join(seg.get("InputIDs") or []), seg.get("OccurrencePolicy", ""), seg.get("Termination", "")))
        for out in surface.get("Outputs") or []:
            add("  output %-26s channel=%-7s framing=%r policy=%s" % (out["ID"], out.get("Channel", ""), out.get("Framing", ""), out.get("AdditionalOutputPolicy", "")))
        add("")
    for vec in spec.get("AcceptanceVectors") or []:
        add("Acceptance vector %s:" % vec.get("ID"))
        raw_in = vec.get("RawInput") or {}
        if raw_in:
            add("  stdin: %r" % raw_in.get("Value"))
        raw_out = vec.get("RawOutput") or {}
        if raw_out:
            add("  stdout (exact oracle): %r" % raw_out.get("Value"))
        for binding in vec.get("OutputBindings") or []:
            add("  output %s = %r" % (binding.get("OutputID"), binding.get("Value")))
    add("")
    add("DEFERRED SEMANTICS")
    add("==================")
    for ds in spec.get("DeferredSemantics") or []:
        lines.extend(wrap("  - %s: " % ds.get("ID"), ds.get("Statement") or ""))
    add("")

    add("RESOLVED IMPLEMENTATION CHOICES (%d) -- full decisions, no truncation" % len(impl["interface_resolutions"]))
    add("=" * 60)
    add("")
    for res in impl["interface_resolutions"]:
        add("  - %s" % res.get("UnresolvedID", ""))
        lines.extend(wrap("      ", res.get("Decision") or ""))
    add("")

    add("SEMANTIC RELATIONS (%d over %d sources)" % (len(impl["semantic_relations"]), len(impl["semantic_sources"])))
    add("=" * 40)
    for rel in impl["semantic_relations"]:
        add("  - %-48s kind=%s" % (rel.get("ID", ""), rel.get("Kind", "")))
    add("")

    arch = impl["architecture"][0]["specification"]
    add("ARCHITECTURE (%d components)" % len(arch.get("Components") or []))
    add("=" * 30)
    for comp in arch.get("Components") or []:
        add("  - %s" % comp.get("ID"))
    for dep in arch.get("Dependencies") or []:
        add("    %s -> %s" % (dep.get("FromComponentID") or dep.get("From"), dep.get("ToComponentID") or dep.get("To")))
    add("")

    add("BEHAVIOR UNITS")
    add("==============")
    for b in impl["behavior_units"]:
        add("  - %-48s class=%-8s component=%s" % (b.get("ID"), b.get("Class"), b.get("ComponentID")))
    add("")

    add("VERIFICATION MATRIX (%d oracles)" % len(impl["verification"]))
    add("=" * 34)
    add("")
    for v in impl["verification"]:
        ver = v.get("specification") or {}
        polarity = "positive" if ver.get("Positive") else ("negative" if ver.get("Negative") else "unstated")
        add("  %s" % v.get("node_id"))
        add("    strategy: %s   oracle: %s   polarity: %s" % (ver.get("Strategy", ""), ver.get("OracleClass", ""), polarity))
        if ver.get("BehaviorUnitIDs"):
            add("    attests behavior units: %s" % ", ".join(ver["BehaviorUnitIDs"]))
        if ver.get("SemanticRelationIDs"):
            add("    attests relations:      %s" % ", ".join(ver["SemanticRelationIDs"]))
        bindings = ver.get("OracleBindings") or []
        for binding in bindings:
            lines.extend(wrap("    binding: ", json.dumps(binding)))
        add("")

    add("EXECUTION UNITS")
    add("===============")
    for u in plan["units"]:
        add("  %d. %-16s role=%-18s tools=%s" % (u.get("order", 0), u["path"], u["role"], ",".join(u.get("tools") or [])))
        add("     obligations=%d verifications=%d behavior-units=%d" % (len(u.get("obligation_ids") or []), len(u.get("verification_ids") or []), len(u.get("behavior_unit_ids") or [])))
    add("")
    add("PLANNED SOURCE BINDINGS")
    add("=======================")
    for b in impl["planned_source_bindings"]:
        add("  - " + ", ".join("%s=%s" % (k, v) for k, v in b.items()))
    add("")
    add("Compiled plan JSON: %d bytes; graph %s revision %d." % (total, plan["graph_id"], plan["graph_revision"]))

    body = "\n".join(lines) + "\n"
    Path(out_path).write_text(body, encoding="utf-8")
    print("written", len(body), "bytes to", out_path)


if __name__ == "__main__":
    main()
