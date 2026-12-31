"""Turns what was read from the pages into one file: which titles were nominated for what, and which won.
Titles are matched to TMDB by way of the article's Wikidata entry, never by name alone."""
import glob,gzip,json,os,re,sys,collections
from parse import *
from wiki import api
from data import ask
AWARDS=[("oscars","Academy Awards"),("globes","Golden Globe Awards"),("bafta","BAFTA Film Awards"),("emmys","Primetime Emmy Awards"),("cannes","Cannes Film Festival"),("venice","Venice Film Festival"),("berlin","Berlin International Film Festival"),("sundance","Sundance Film Festival"),("tiff","Toronto International Film Festival"),("razzies","Golden Raspberry Awards")]
FEST={"cannes","venice","berlin","sundance","tiff"}
COMPS={"In Competition"}
def target(l):
    l=l.split("#")[0].strip().replace("_"," "); l=re.sub(r" \((season|series) \d+\)$","",l)
    l=re.sub(r" season \d+$","",l)
    for x in ("American Crime Story","American Horror Story","Prime Suspect"):  # TMDB has these as one show
        if x in l: l=x
    return l[:1].upper()+l[1:]
def sundance():
    out=collections.defaultdict(list); t=clean(json.load(open(glob.glob("aw/extra-0-List of Sundance*")[0]))["text"]).replace("U. S.","U.S.").replace("World Cinema: D","World Cinema D"); y=0
    for l in t.split("\n"):
        m=re.match(r"^=+ *(\d{4}) *=+",plain(l)) or re.match(r"^=+.*?\b((19|20)\d\d)\]?\]? *=+",l)
        if m: y=int(m[1]); continue
        if not l.startswith("*") or not y: continue
        f,_=films(l)
        if not f: continue
        m=re.match(r"^(.*?)\s*(?::|\s[–—-]\s*|[–—])\s*(.*)$",re.sub(r"\[\[[^\]]*\]\]",lambda k:k[0].replace("-","\x01").replace("–","\x02").replace(":","\x03"),unlist(l)))
        if not m: continue
        fix=lambda s:plain(s.replace("\x01","-").replace("\x02","–").replace("\x03",":"))
        n=fix(m[1])
        w=re.split(r"''",m[2])[0]; who=re.sub(r"\s+(for|in)$","",fix(w)).strip(" ,–-:")
        if re.search(r"short|tribute|fellowship|lab |grant|filmmakers? award|producer|global filmmaking",n.lower()) or not n or len(n)>95: continue
        n=re.sub(r"\s+"," ",n); n=re.sub(r"^(.*?(?:Prize|Award|Trophy))[:,]? +((?:U\.S\. |US |World Cinema |World )?(?:Cinema )?(?:Dramatic|Documentary))$",r"\1: \2",n)
        if re.match(DIV,who.lower()):
            n+=": "+re.match(r"((?:U\.? ?S\.? |World Cinema:? )?(?:Dramatic|Documentary))",who,re.I)[1].replace("Cinema:","Cinema") if re.match(r"((?:U\.? ?S\.? |World Cinema:? )?(?:Dramatic|Documentary))",who,re.I) else ""; who=""
        if who.lower().startswith(("best of next","next")): n+=": NEXT"; who=""
        out[y].append((n,f[0][0],f[0][1],who[:90],True))
    return out
BAD=re.compile(r"\[\[|the following|award of the best selection|restored|on cinema|staff pick|filmmakers award|\bby\b|persol|audentia| for empire|best participation|commended|visions award|toronto(?! film)")
PLACES={"first":"First runner-up","second":"Second runner-up","2nd":"Second place","3rd":"Third place","4th":"Fourth place","5th":"Fifth place"}
def norm(a,c,w,won):
    """One spelling for each prize. Runners-up and special mentions go with the prize they came second for."""
    c=re.sub(r"\s+"," ",c.replace("’","'")).strip(" '\"*:"); c=re.sub(r": the prize was.*","",c,flags=re.I); l=c.lower()
    if a not in FEST: return c,w,won
    if BAD.search(l): return None
    c=re.sub(r" \(tie\)$","",c); l=c.lower()
    if a=="cannes":
        if l.startswith("grand prix") and "festival" in l: c="Grand Prix du Festival"
        elif l in("grand prix spécial du jury","grand prize of the jury","grand prix du jury"): c="Grand Prix"
        elif l=="prix du jury": c="Jury Prize"
        elif l=="jury special prize": c="Special Jury Prize"
        elif l=="best comedy award": c="Best Comedy"
    if l.startswith("special mention") or l.startswith("honourable mention") or l.startswith("honorable mention"): c="Special Mention"+(" Latin American Cinema" if "latin" in l else "")
    if a=="venice":
        if l.startswith("volpi cup special"): c="Volpi Cup Special Mention"
        if l in("grand special jury prize",): c="Special Jury Prize"
        if l in("silver lion for best direction","best director"): c="Silver Lion for Best Director"
        c=re.sub("ScreenPlay|\\(screenplay\\)","Screenplay",c).replace("Osella Screenplay","Osella for Best Screenplay").replace(" for Best Young Actor","")
        if l=="best actress": c="Best Actress"
    if a=="berlin":
        c=re.sub(r"an outstanding","Outstanding",c,flags=re.I).replace("single achievement","Single Achievement").replace("artistic contribution","Artistic Contribution").replace("artistic achievement","Artistic Contribution").replace("Alfred-Bauer","Alfred Bauer")
        c=re.sub(r":? \((.*?)\)$","",c)
        if c.startswith("Outstanding Artistic"): c="Silver Bear for "+c
        if re.search(r"jury grand prix|grand prize of the jury",c.lower()): c="Silver Bear Grand Jury Prize"
        if "special jury prize" in c.lower(): c="Silver Bear Special Jury Prize"
        c=c.replace("Best Script","Best Screenplay").replace("Best Music","Best Film Music").replace("Special Recognition","Special Mention")
    if a=="sundance":
        c=re.sub(r",? presented by.*","",c,flags=re.I).replace("U. S.","U.S.").replace("Us ","U.S. ").replace("US ","U.S. ").replace("World Cinema: ","World Cinema ")
        m=re.fullmatch(r"(U\.S\.|World Cinema) (Dramatic|Documentary)",c)
        if m and not won: c+=" Competition"
        c=c.replace("World Documentary Competition","World Cinema Documentary Competition")
        c=re.sub(r"^Independent Film Competition: (\w+)$",r"U.S. \1 Competition",c); c=re.sub(r"^World Cinema Competition: (\w+)$",r"World Cinema \1 Competition",c)
        c=re.sub(r"^(World Cinema)? ?(Grand Jury Prize|Audience Award|Jury Prize|Directing Award|Screenwriting Award|Cinematography Award|Editing Award|Excellence in Cinematography Award): (Dramatic|Documentary)$",lambda m:"%s: %s%s"%(m[2],"World Cinema " if m[1] else "U.S. " if True else "",m[3]),c)
        c=re.sub(r"^(U\.S\.|World Cinema) (Dramatic|Documentary) (.*(?:Prize|Award|Recognition).*)$",r"\3: \1 \2",c)
        c=re.sub(r"^World Cinema (Grand Jury Prize|Audience Award|Directing Award|Special Jury Prize|Jury Prize|Screenwriting Award|Cinematography Award|Editing Award): (Dramatic|Documentary)",r"\1: World Cinema \2",c)
        c=re.sub(r": (Dramatic|Documentary)$",r": U.S. \1",c)
        if re.match(r"(U\.S\.|World Cinema) (Dramatic|Documentary)$",c) or re.search(r"filmmaking|web|series|exhibition",c.lower()): return None
        c=re.sub(r"^U\.S\. (Grand Jury Prize|Audience Award|Directing Award)","\\1",c)
        c=re.sub(r"^(U\.S\.|World Cinema) (Dramatic|Documentary) Directing$",r"Directing Award: \1 \2",c)
        c=re.sub(r"^Excellence in Cinematography","Cinematography",c); c=re.sub(r"^(Best of )?NEXT Audience Award$","Audience Award: NEXT",c).replace("NEXT Innovator Prize","NEXT Innovator Award")
        c=re.sub(r"^World Cinema (Audience|Screenwriting) Award$",r"\1 Award: World Cinema",c)
    if a=="venice": c=c.replace("Feature film","Feature Film")
    if a=="tiff":
        c=re.sub(r"^People's Choice (Midnight Madness|Documentary)$",r"People's Choice Award: \1",c).replace("Grolsch Film Works ","")
        c=re.sub(r"\(((Drama|Documentary|Midnight Madness)[^)]*)\)",r": \1",c).replace(" : ",": ").replace(": Drama","")
        w0=""
        m=re.search(r",? *(first|second|2nd|3rd|4th|5th)?,? *(runner[- ]?up|place)$",c,re.I)
        if m: w0=PLACES.get((m[1] or "").lower(),"Runner-up"); c=c[:m.start()]
        m=re.search(r"[ ,–-]*(honou?rable mention|special jury citation|special citation|special mention)$",c,re.I)
        if m: w0="Special mention"; c=c[:m.start()]
        c=re.sub(r",? Winner$","",c); c=re.sub(r"^(Documentary|Midnight Madness)$",r"People's Choice Award: \1",c)
        c=re.sub(r"Award, (Doc|Mid)",r"Award: \1",c); c=re.sub(r"Documentaries$","Documentary",c)
        if c=="People's Choice": c="People's Choice Award"
        if c.startswith("Amplify Voices"): c="Amplify Voices"
        if w0: w=w0; won=False
    return c.strip(" ,:–-"),w,won
def everything():
    sun=sundance()
    for a,_ in AWARDS:
        for y in range(2026,1925,-1):
            d=load(a,y); r=[]
            if d and d["text"]:
                if a=="bafta" and y<1970:  # there the winner is a bold line above the list
                    d["text"]=re.sub(r"(?m)^''' *(?=[^\n]*\[\[)([^\n=]{4,200}?) *''' *(?:\(.*\))?(?:<ref.*)?$",lambda m:"*'''"+m[1]+"'''",d["text"])
                if a in FEST: r=festival(a,d["text"])
                else: r=award(a,d["text"])[0]
            if a=="sundance":
                r=[x for x in r if not x[4]]
                r=sun.get(y,[])+r
            r=[(c.strip("' :"),target(l),t.strip(),"" if "[" in w or "ensemble of" in w or "presented" in w else w.strip(" ,"),bool(x)) for c,l,t,w,x in r]
            r=[(n[0],l,t,n[1],n[2]) for c,l,t,w,x in r if l and t for n in [norm(a,c,w,x)] if n]
            # Two prizes on this page name only the person.
            only={"Wesley Snipes":("One Night Stand (1997 film)","One Night Stand"),"Robin Tunney":("Niagara, Niagara","Niagara, Niagara")}
            r=[(c,)+only[l]+(t,x) if a=="venice" and l in only else (c,l,t,w,x) for c,l,t,w,x in r]
            if a in FEST and not any(x[4] for x in r) : continue
            if a=="venice":  # its pages are kept by number, and it paused more than once
                n=y-1943; y={1:1932,2:1934}.get(n,n+1932 if n<8 else n+1939 if n<34 else y)
            if len(r)>=1: yield a,y,r
def resolve(names):
    ids=json.load(open("awids.json")) if os.path.exists("awids.json") else {}
    todo=[n for n in names if n not in ids]
    print(len(names),"articles,",len(todo),"to look up",flush=True)
    for i in range(0,len(todo),50):
        part=todo[i:i+50]; r=api(action="query",prop="pageprops",ppprop="wikibase_item",redirects="1",titles="|".join(part))["query"]
        to={}
        for k in ("normalized","redirects"):
            for x in r.get(k,[]): to[x["from"]]=x["to"]
        got={p["title"]:p.get("pageprops",{}).get("wikibase_item","") for p in r["pages"]}
        for n in part:
            e=n
            for _ in range(4): e=to.get(e,e)
            ids[n]=got.get(e,"")
        if i%1000==0: json.dump(ids,open("awids.json","w")); print(i,flush=True)
    json.dump(ids,open("awids.json","w"))
    facts=json.load(open("awfacts.json")) if os.path.exists("awfacts.json") else {}
    todo=sorted({q for q in ids.values() if q}-set(facts)); print(len(todo),"entries to read",flush=True)
    for i in range(0,len(todo),150):
        part=todo[i:i+300]
        r=ask("SELECT ?i (SAMPLE(?m) AS ?movie) (SAMPLE(?s) AS ?show) (MIN(YEAR(?d)) AS ?year) (MIN(YEAR(?b)) AS ?start) WHERE { VALUES ?i { %s } OPTIONAL{?i wdt:P4947 ?m} OPTIONAL{?i wdt:P4983 ?s} OPTIONAL{?i wdt:P577 ?d} OPTIONAL{?i wdt:P580 ?b} } GROUP BY ?i"%" ".join("wd:"+q for q in part))
        if r and "error" in r[0]: print(r[0]); break
        for q in part: facts[q]={}
        for x in r: facts[x["i"]]={k:int(v) for k,v in x.items() if k!="i" and v.lstrip("-").isdigit()}
        json.dump(facts,open("awfacts.json","w"))
    return ids,facts
if __name__=="__main__":
    rows=list(everything()); names=sorted({x[1] for _,_,r in rows for x in r})
    print(len(rows),"years,",sum(len(r) for _,_,r in rows),"entries")
    json.dump(rows,open("awrows.json","w"))
    if "read" not in sys.argv: resolve(names)
