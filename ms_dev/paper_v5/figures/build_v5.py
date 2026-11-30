# Assembles paper v5: stylesheet from v4_full, comments stripped, figure placeholders filled.
import json, re
OUT = "/tmp/claude-3092/-home-nxclab-llumnix-reproduce/b0b225f9-4bb9-5e09-b1e7-0448acfb4194/scratchpad/fluidserve_paper_v5.html"
head = open("paper5/v4_full.html").read().split("<main>", 1)[0]
head = re.sub(r"<title>.*?</title>", "<title>FluidServe 원고 5판</title>", head, count=1)
head = head.replace("</style>", ".l70.dash{stroke-width:1.2;stroke-dasharray:3 3}\n</style>", 1)
frag = open("paper5/v5_final.html").read()
frag = frag[frag.index("<main"):]
frag = re.sub(r"<!--.*?-->", "", frag, flags=re.S)
c = json.load(open("charts_all.json"))
for k, v in c.items(): frag = frag.replace("{{" + k + "}}", v)
left = re.findall(r"\{\{[^}]*\}\}", frag)
print("unfilled", left, "가격" in frag, len(head + frag))
open(OUT, "w").write(head + frag)
