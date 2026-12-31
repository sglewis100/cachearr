"""Fetches each award's yearly pages from Wikipedia, one a second, and keeps them."""
import json,os,time,urllib.error
from wiki import api
def o(n): return "%d%s"%(n,"th" if 10<=n%100<=20 else {1:"st",2:"nd",3:"rd"}.get(n%10,"th"))
END=2026
S={"oscars":(1929,lambda y:"%s Academy Awards"%o(y-1928)),"globes":(1944,lambda y:"%s Golden Globe Awards"%o(y-1943)),"bafta":(1949,lambda y:"%s British Academy Film Awards"%o(y-1947)),
"emmys":(1949,lambda y:"%s Primetime Emmy Awards"%o(y-1948)),"razzies":(1981,lambda y:"%s Golden Raspberry Awards"%o(y-1980)),"cannes":(1946,lambda y:"%d Cannes Film Festival"%y),
"venice":(1944,lambda y:"%s Venice International Film Festival"%o(y-1943)),"berlin":(1951,lambda y:"%s Berlin International Film Festival"%o(y-1950)),"sundance":(1985,lambda y:"%d Sundance Film Festival"%y),"tiff":(1976,lambda y:"%d Toronto International Film Festival"%y)}
names=[(a,y,f(y)) for a,(s,f) in S.items() for y in range(s,END+1)]
names+=[("extra",0,p) for p in ("List of Sundance Film Festival award winners","Toronto International Film Festival People's Choice Award")]
got=miss=0
for a,y,p in sorted(names,key=lambda x:-x[1]):
    f="aw/%s-%d-%s.json"%(a,y,p.replace("/","_")[:60])
    if os.path.exists(f): got+=1; continue
    for k in range(4):
        try: r=api(action="parse",page=p,prop="wikitext",redirects="1"); break
        except urllib.error.HTTPError as e:
            if e.code!=429 and e.code<500: raise
            time.sleep(int(e.headers.get("Retry-After") or 30))
    else: print("gave up",p,flush=True); break
    if "error" in r and r["error"].get("code")=="maxlag": time.sleep(5); continue
    json.dump({"award":a,"year":y,"page":p,"title":r.get("parse",{}).get("title"),"text":r.get("parse",{}).get("wikitext"),"error":r.get("error",{}).get("code")},open(f,"w"))
    got+="error" not in r; miss+="error" in r
    if "error" in r: print("none",a,y,p,flush=True)
print("done",got,"missing",miss,flush=True)
