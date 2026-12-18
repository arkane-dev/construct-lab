"""The launch's package list, written to requirements.txt before a launch.

The first line is the Python version, then one name==version per package. A package that's
installed only because another asks for it under a marker keeps that marker, so the list installs
on another platform: pywin32 from a Windows launch is skipped on a Linux cluster.
"""
import re, sys, importlib.metadata as m
print(sys.version.split()[0])
norm = lambda n: re.sub(r"[-_.]+", "-", n).lower()
dists = {}
for d in m.distributions():
    if d.metadata["Name"]:
        dists.setdefault(norm(d.metadata["Name"]), d)
# Who asks for each package, and under which marker. An extra counts as asked for: its clause
# goes, and any platform condition with it stays.
EXTRA = r"""extra\s*==\s*['"][^'"]*['"]"""
def unextra(mk):
    mk = re.sub(r"\s+and\s+" + EXTRA + "|" + EXTRA + r"\s+and\s+", "", mk).strip()
    return None if not mk or re.fullmatch(r"\(?\s*" + EXTRA + r"\s*\)?", mk) else mk
asks = {n: [] for n in dists}
for n, d in dists.items():
    for r in d.requires or []:
        req, _, mk = r.partition(";")
        dep = norm(re.match(r"\s*([A-Za-z0-9._-]+)", req).group(1))
        if dep in asks and dep != n:
            mk = mk.strip()
            asks[dep].append((n, unextra(mk) if mk else None))
# Each package's marker: "always", or the markers under which something needs it. Packages the
# user installed by name (pip and uv write REQUESTED) are always kept.
need = {n: "always" if not asks[n] or d.read_text("REQUESTED") is not None else frozenset()
        for n, d in dists.items()}
for _ in range(len(dists)):
    changed = False
    for n in dists:
        if need[n] == "always":
            continue
        got = set()
        for p, mk in asks[n]:
            mp = need[p]
            if mp == "always":
                if mk is None:
                    got = "always"
                    break
                got.add(mk)
            else:
                got |= {a if mk is None else f"({a}) and ({mk})" for a in mp}
        if got != "always" and (len(got) > 6 or any(len(x) > 300 for x in got)):
            got = "always"
        got = got if got == "always" else frozenset(got)
        if got != need[n]:
            need[n], changed = got, True
    if not changed:
        break
for n, d in sorted(dists.items()):
    mk = need[n]
    line = f"{d.metadata['Name']}=={d.version}"
    if mk != "always" and mk:
        line += " ; " + " or ".join(sorted(f"({x})" for x in mk))
    print(line)
