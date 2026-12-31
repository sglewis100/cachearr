"""Makes awards.json.gz for Cachearr out of what awbuild.py read, and says what doesn't look right."""
import collections,gzip,io,json,re,sys
from build import AWARDS,FEST
rows=json.load(open("awrows.json")); ids=json.load(open("awids.json")); facts=json.load(open("awfacts.json"))
EITHER=re.compile("Limited Series|Television Movie")
def kind(a,c):
    if EITHER.search(c): return "either"
    if a=="emmys" or a=="globes" and c.startswith("TV"): return "show"
    return "movie"
YEARS={"My Left Foot":1989,"Happening (film)":2021}  # Wikidata has another date first
REMADE={"The Hasty Heart"}  # the page means a later version
titles,index,awards,odd,lost=[],{},[],[],collections.Counter()
def title(a,y,c,link,name):
    q=ids.get(link,""); f=facts.get(q,{}); k=kind(a,c)
    if k=="either": k="movie" if f.get("movie") and not f.get("show") else "show"
    if k=="show" and not f.get("show") and f.get("movie"): k="movie"
    if k=="movie" and not f.get("movie") and f.get("show") and a in("globes","razzies"): k="show"
    n=f.get(k,0); year=f.get("start" if k=="show" else "year",0) or f.get("year",0)
    year=YEARS.get(link,year)
    if n and year and k=="movie" and not y-7<=year<=y+1:  # an old film can still win, a later one can't have
        odd.append((a,y,c,name,link,year))
        if year>y or link in REMADE: n=0
    if n and year and k=="show" and year>y: odd.append((a,y,c,name,link,year)); n=0
    if not n: lost[a]+=1; year=0
    key=(k,n) if n else (k,0,name)
    if key not in index:
        index[key]=len(titles); titles.append({"kind":k,"tmdbId":n,"title":name,"year":year,"poster":"","genres":None})
    return index[key]
for a,name in AWARDS:
    years=[]
    for b,y,r in rows:
        if b!=a: continue
        cats={}
        for c,l,t,w,won in r:
            e={"t":title(a,y,c,l,t)}
            if w: e["p"]=w
            if won: e["w"]=True
            have=cats.setdefault(c,[])
            same=[x for x in have if x["t"]==e["t"] and x.get("p","")==w]
            if same: same[0].update({"w":True} if won else {})
            else: have.append(e)
        # the films in competition come last
        order=sorted(cats,key=lambda c:bool(re.search(r"^In Competition$|Competition$|^Platform$",c)))
        years.append({"year":y,"categories":[{"name":c,"entries":cats[c]} for c in order]})
    awards.append({"id":a,"name":name,"years":years})
for t in titles:
    if not t["genres"]: del t["genres"]
    if not t["poster"]: del t["poster"]
raw=json.dumps({"titles":titles,"awards":awards},ensure_ascii=False,separators=(",",":")).encode()
b=io.BytesIO()
with gzip.GzipFile(fileobj=b,mode="wb",mtime=0,compresslevel=9) as z: z.write(raw)
out=sys.argv[1] if len(sys.argv)>1 else "awards.json.gz"; open(out,"wb").write(b.getvalue())
n=sum(len(c["entries"]) for a in awards for y in a["years"] for c in y["categories"])
print(len(titles),"titles,",sum(1 for t in titles if t["tmdbId"]),"matched;",n,"entries;",len(raw)//1024,"KB,",len(b.getvalue())//1024,"KB packed")
print("entries without a number:",dict(lost)); print(len(odd),"odd years"); 
for x in odd[:60]: print("  ",x)
win=collections.Counter(); wl=[]
for a in awards:
    for y in a["years"]:
        for c in y["categories"]:
            for e in c["entries"]:
                if e.get("w") and not titles[e["t"]]["tmdbId"]: win[a["id"]]+=1; wl.append((a["id"],y["year"],c["name"],titles[e["t"]]["title"]))
print("winners without a number:",dict(win)); import random; random.seed(1)
for x in random.sample(wl,min(45,len(wl))): print("  ",x)
