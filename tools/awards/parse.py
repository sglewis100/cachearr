import json,glob,re,collections,sys
LINK=re.compile(r"\[\[([^\]|#]+)(?:#[^\]|]*)?(?:\|([^\]]*))?\]\]")
def clean(t):
    t=re.sub(r"<!--.*?-->","",t,flags=re.S)
    t=re.sub(r"<ref[^>]*/>","",t); t=re.sub(r"<ref[^>]*>.*?</ref>","",t,flags=re.S|re.I)
    t=re.sub(r"\[\[(?:File|Image):(?:[^\[\]]|\[\[[^\]]*\]\])*\]\]","",t,flags=re.I)
    t=re.sub(r"\{\{(?:lang|nihongo|nowrap|small|nobr|sort(?:name)?|transl?|interlanguage link|ill)\|([^{}]*)\}\}",lambda m:pick(m[0]),t,flags=re.I)
    return t.replace("&nbsp;"," ").replace("&ndash;","–").replace("{{spaced ndash}}"," – ").replace("{{snd}}"," – ").replace("{{ndash}}","–")
def pick(s):
    p=s[2:-2].split("|"); n=p[0].lower()
    if n in("ill","interlanguage link"): return "[[%s]]"%p[1] if len(p)>1 else ""
    if n.startswith("lang") or n=="transl":
        q=[x for x in p[1:] if not re.match(r"\s*\w+\s*=",x)]; return "|".join(q[1:]) if n in("lang","transl") else q[0] if q else ""
    return "|".join(p[1:])
def plain(s):
    s=LINK.sub(lambda m:m[2] or m[1],s); s=re.sub(r"\{\{[^{}]*\}\}|<[^>]*>|'{2,}","",s); return re.sub(r"\s+"," ",s).strip(" :–-*|")
def sections(t):
    out=[];at=0;name="";lvl=1;path=[]
    for m in list(re.finditer(r"^(=+) *(.*?) *=+ *$",t,re.M))+[None]:
        out.append((tuple(path),t[at:m.start() if m else None]))
        if not m: break
        lvl=len(m[1]); path=[p for p in path if p[0]<lvl]+[(lvl,plain(m[2]).lower())]; at=m.end()
    return [(tuple(n for _,n in p),b) for p,b in out]
def tables(b):
    """Yields (table text) at the top level, and the rest."""
    out=[];rest=[];depth=0;cur=[]
    for l in b.split("\n"):
        s=l.strip().lstrip(":")
        if s.startswith("{|"): depth+=1
        if depth: cur.append(l)
        else: rest.append(l)
        if s.startswith("|}") and not s.startswith("|}}") and depth:
            depth-=1
            if not depth: out.append("\n".join(cur)); cur=[]
    if cur: out.append("\n".join(cur))
    return out,"\n".join(rest)
def cells(t):
    """Rows of (header?, attributes, text)."""
    rows=[];row=[];
    lines=t.split("\n")[1:]
    # a table within a cell reads as part of the same one
    for l in lines:
        s=l.strip()
        if s.startswith("|}") and not s.startswith("|}}"): continue
        if s.startswith("|-") or s.startswith("{|"):
            if row: rows.append((rowattr,row)); 
            row=[]; rowattr=s; continue
        if s.startswith("|+"): continue
        if s.startswith(("|","!")) :
            h=s[0]=="!"; body=s[1:]
            for c in re.split(r"\|\||!!" if h else r"\|\|",body):
                m=re.match(r"^([^\[\]{}|]*(?:\{\{[^{}]*\}\})?[^\[\]{}|]*)\|(?!\|)(.*)$",c,re.S)
                a,x=(m[1],m[2]) if m and ("=" in m[1] or "{{" in m[1]) else ("",c)
                if not row and not rows: rowattr=locals().get("rowattr","")
                row.append([h,a,x])
        elif row: row[-1][2]+="\n"+l
    if row: rows.append((locals().get("rowattr",""),row))
    out=[];hang={}   # cells that reach down into the next rows
    for attr,row in rows:
        new=[];col=0;row=list(row)
        while row or col in hang:
            if col in hang:
                n,c=hang[col]; new.append(c); hang[col]=(n-1,c)
                if n<=1: del hang[col]
            else:
                c=row.pop(0); m=re.search(r'rowspan *= *"?(\d+)',c[1]); new.append(c)
                if m and int(m[1])>1: hang[col]=(int(m[1])-1,[c[0],c[1],c[2]])
            col+=1
        out.append((attr,new))
    return out
ITAL=re.compile(r"(?<!')'{2}(?!')\s*[\"“]?\s*\[\[([^\]|#]+)(?:#[^\]|]*)?(?:\|((?:[^\]])*))?\]\]")
NAMES={}
def learn(t):
    NAMES.clear()
    for m in ITAL.finditer(re.sub(r"'{5}","''",re.sub(r"(?<!')'{3}(?!')","",t))): NAMES.setdefault((m[2] or m[1]).replace("''","").strip().lower(),m[1].strip())
def films(line):
    """The titles in italics, and whether the line is set in bold."""
    s=line; bold="'''" in s
    s=re.sub(r"'{5}","''",s); s=re.sub(r"'{3}","",s)
    out=[(m[1].strip(),(m[2] or m[1]).replace("''","").strip()) for m in ITAL.finditer(s)]
    if not out:  # italics inside the link
        out=[(m[1].strip(),m[2].replace("''","").strip()) for m in re.finditer(r"\[\[([^\]|#]+)\|\s*''([^\]]*?)''[^\]]*\]\]",s)]
    # a title that's linked elsewhere on the page only
    have={x for _,x in out}
    for m in re.finditer(r"(?<!')'{2}(?!')([^'\[\]{}|]+(?:'[^'\[\]{}|]+)*)'{2}(?!')",s):
        n=m[1].strip()
        if n.lower() in NAMES and n not in have: out.append((NAMES[n.lower()],n)); have.add(n)
    return out,bold

FILM={"oscars","globes","bafta","razzies","emmys"}
def canon(a,s):
    s=re.sub(r"\s+"," ",s.lower().replace("–","-"))
    has=lambda *w:any(x in s for x in w)
    if has("honorary","fellowship","lifetime","technical","thalberg","hersholt","demille","burnett","juvenile","newcomer","debut","rising","promising","new star","international stardom","world film favorite","henrietta","merit","special award","special achievement","redeemer","barry l. bumstead","short"): return None
    tv=has("television","miniseries","limited","series")
    who="Supporting " if has("supporting") else ""
    act=("Actress" if has("actress","female actor","female") else "Actor" if has("actor","male") else "") or ("Performer" if a in("oscars","globes","bafta","emmys") and has("performance by") else "")
    if a=="emmys":
        if has("guest","directing","writing","direction","director","writer","single program","single performance","engineering","commercial","news","sports","children","special class","individual","camera","music","cinematography","editing","choreograph","costume","classical","art direction"): return None
        k="Drama" if has("drama") else "Comedy" if has("comedy") else "Limited Series or Movie" if has("limited","miniseries","movie","special") else "Variety" if has("variety") else ""
        if act: 
            return "%s%s in a %s"%(who or "Lead ",act,k+(" Series" if k in("Drama","Comedy") else "")) if k and k!="Variety" else None
        if has("reality","competition"): return "Reality Competition" if has("competition") else "Reality Program"
        if has("animated"): return "Animated Program"
        if has("talk"): return "Talk Series"
        if has("television movie","tv movie","made for television movie"): return "Television Movie"
        if has("limited","miniseries","anthology"): return "Limited Series"
        if has("variety"): return "Variety Series"
        if has("drama series","dramatic series","series - drama","drama show","drama program","dramatic program"): return "Drama Series"
        if has("comedy series","series - comedy","comedy show","comedy program","situation comedy","humorous"): return "Comedy Series"
        return None
    if a=="globes" and tv:
        if act:
            if who: return None if False else "TV Supporting "+act
            k="Drama" if has("drama") else "Musical or Comedy" if has("musical","comedy") else "Limited Series or Movie"
            if has("miniseries","limited","anthology") : k="Limited Series or Movie"
            return "TV %s – %s"%(act,k)
        if has("miniseries","limited","anthology","television film","television movie","motion picture made"): return "TV Limited Series or Movie"
        if has("drama"): return "TV Series – Drama"
        if has("musical","comedy"): return "TV Series – Musical or Comedy"
        return "TV Series" if has("series") else None
    if a=="bafta" and tv: return None
    if a=="razzies":
        if has("decade","century"): return None
        if act: return "Worst "+who+act
        for w,n in (("picture","Worst Picture"),("director","Worst Director"),("screenplay","Worst Screenplay")): 
            if w in s and not has("decade","century"): return n
        if has("remake","rip-off","sequel","prequel"): return "Worst Remake, Rip-off or Sequel"
        if has("couple","combo","ensemble"): return "Worst Screen Combo"
        return None
    if act:
        k=""
        if a=="globes" and not who: k=" – Drama" if has("drama") else " – Musical or Comedy" if has("musical","comedy") else ""
        if a=="bafta" and has("british actor","british actress"): k=" (British)"
        if a=="bafta" and has("foreign"): k=" (Foreign)"
        return "Best "+who+act+k
    if has("animated"): return "Best Animated Film"
    if has("documentary"): return "Best Documentary"
    if has("international","foreign","non-english","not in the english"): return "Best International Film"
    if has("cinematic and box office","box office"): return "Cinematic and Box Office Achievement"
    if has("outstanding british","best british film","alexander korda","british film"): return "Outstanding British Film"
    if has("adapt","another medium","previously produced","based on"): return "Best Adapted Screenplay"
    if has("directly for","original screenplay","original motion picture story","story and screenplay"): return "Best Original Screenplay"
    if has("screenplay"): return "Best Screenplay"
    if has("direct") and not has("art direct","directly"): return "Best Director"
    if has("cinematography"): return None
    if has("motion picture","best picture","best film","outstanding picture","outstanding production","unique and artistic","film from any","worst picture") and not has("score","song","sound","editing","story","writing","design","costume","effects","music ","title"):
        k=""
        if a=="globes": k=" – Drama" if has("drama") else " – Musical or Comedy" if has("musical","comedy") else ""
        return "Best Picture"+k if a!="bafta" else "Best Film"
    return None

def heading(s):
    """What a line that names a category says, targets of links included."""
    m=re.search(r"\{\{Award category(.*)",s,re.I)
    if m: s=m[1]
    return " ".join([m[1]+" "+(m[2] or "") for m in LINK.finditer(s)]) or plain(s)

DAG=re.compile(r"dagger|‡|†|\{\{won|✓|winner",re.I)
def entries(a,cat,lines):
    out=[]
    for l in lines:
        m=re.match(r"^\s*([*:#]*)\s*(.*)$",l); f,b=films(m[2])
        if not f: continue
        if not cat[0:].count("Act"): f=f[:1]
        who=""
        if "Act" in cat or "Performer" in cat or "Combo" in cat or "Director" in cat:
            head=re.split(r"''+\s*[\"“]?\s*\[\[|\[\[[^\]|]*\|\s*''",re.sub(r"'{3,5}","''",m[2]))[0]
            who=plain(head); who=re.sub(r"\s+(for|in|as)$","",who).strip(" –-—,:")
            if not who and len(re.findall(r"''",m[2]))>1: # the film comes first
                t=re.split(r"\s[–—-]\s",plain(m[2])); who=t[1] if len(t)>1 else ""
        out.append([len(m[1]),b,bool(DAG.search(m[2])),f,who[:90]])
    if not out: return [],"none"
    lv={x[0] for x in out}
    if any(x[2] for x in out) and not all(x[2] for x in out): w=[x[2] for x in out]; how="mark"
    elif any(x[1] for x in out) and not all(x[1] for x in out): w=[x[1] for x in out]; how="bold"
    elif len(lv)>1: w=[x[0]==min(lv) for x in out]; how="level"
    elif len(out)==1: w=[True]; how="alone"
    else: w=[False]*len(out); how="unknown"
    return [(cat,t,s,x[4],w[i]) for i,x in enumerate(out) for t,s in x[3]],how

STOP=re.compile(r"multiple|presenters|performers|ceremony|see also|references|notes|external|statistics|superlatives|memoriam|by network|by program|by studio|most |honorary|breakdown|changes|broadcast|box office|critical")
def award(a,t):
    """The categories of a prize given on one night."""
    t=clean(t); learn(t); res=[]; how=collections.Counter()
    def do(cat,lines):
        if cat:
            e,h=entries(a,cat,lines); how[h]+=1; res.extend(e)
    for path,b in sections(t):
        if any(STOP.search(p) for p in path): continue
        tv=" ".join(path)
        ts,rest=tables(b)
        cat=canon(a,tv.split()[-0] if False else (path[-1] if path else "")) if path else None; buf=[]
        for l in rest.split("\n"):  # plain lists under headings
            if not l.strip(): continue
            f,_=films(l)
            if not f and not re.match(r"^\s*\*\*",l) and (LINK.search(l) or l.strip().startswith((";","'''","*"))) and len(plain(l))<140:
                c=canon(a,heading(l)); 
                if c or l.strip().startswith(";"): do(cat,buf); cat,buf=c,[]; continue
            if re.match(r"^\s*[*:]",l): buf.append(l)
        do(cat,buf)
        for tb in ts:
            head={}; top={}; group=[None,[]]
            for attr,row in cells(tb):
                col=0
                if all(c[0] for c in row):
                    for h,at,x in row:
                        sp=int((re.search(r'colspan *= *"?(\d+)',at) or [0,1])[1]); n=heading(x)
                        for k in range(col,col+sp): 
                            if sp>1 and len(row)==1: top[k]=n; head[k]=n
                            else: head[k]=n if canon(a,n) and not (a=="globes" and top.get(k)) else (top.get(k,"")+" "+n)
                        col+=sp
                    continue
                rowcat=None
                if row and row[0][0] or (len(row)>1 and not films(row[0][2])[0] and canon(a,heading(row[0][2]))): rowcat=canon(a,heading(row[0][2]))
                lines=[]
                for h,at,x in row:
                    sp=int((re.search(r'colspan *= *"?(\d+)',at) or [0,1])[1])
                    c=rowcat or canon(a,head.get(col,"")); buf=[]
                    first=True
                    for l in x.split("\n"):
                        if not l.strip(): continue
                        f,_=films(l)
                        if not re.match(r"^\s*\*",l) and (not f or "award category" in l.lower()):
                            n=canon(a,heading(l))
                            if n or "award category" in l.lower(): do(c,buf); c,buf=n,[]; first=False; continue
                        buf.append(l)
                    if rowcat: lines+=buf
                    else: do(c,buf)
                    col+=sp
                if rowcat:
                    won="background" in attr.lower() or any("background" in c[1].lower() and films(c[2])[0] for c in row)
                    lines=[l+(" {{won}}" if won and films(l)[0] else "") for l in lines]
                    if group[0]!=rowcat: do(*group); group=[rowcat,[]]
                    group[1]+=lines
                else: do(*group); group=[None,[]]
            do(*group)
    seen=set(); out=[]
    for r in res:
        k=(r[0],r[1],r[3])
        if k in seen: continue
        seen.add(k); out.append(r)
    return out,how
def load(a,y):
    g=glob.glob("aw/%s-%d-*"%(a,y)); 
    return json.load(open(g[0])) if g else None

OTHER=re.compile(r"independent|parallel|fipresci|ecumenical|collateral|critics|fortnight|giornate|autori|short|cinéfondation|cinefondation|orizzonti|horizons|classics|immersive|virtual|final cut|teddy|queer|palm dog|palmdog|generation|kinder|panorama|forum|encounters|perspective|perspektive|crystal|fringe|student|youth|honorary|lifetime|camera|career|jury *$|juries|jurors|jury members|series|tribute|industry|acquisitions|upstream|controcorrente|luigi|lion of the future|first feature|documentary award|unofficial|parallel|other awards|special events|cinema college|nespresso|\bacid\b|prix |trophée|regard|kplus|14plus|children|audience award at|cinéma|sidebar|market|restored|settimana|alfred|international competition for shorts|golden lion for|out of competition|see also|references|external|notes")
COMP=re.compile(r"(in|main|official|international|feature film|features) competition|^competition|venezia \d+$|in competition|films in competition|competing films|official selection.*competition")
DIV=r"(us |u\.s\. |world cinema )?(cinema )?(dramatic|documentary)"
def prize(a,n,who):
    n=re.sub(r"\s+"," ",n).strip(" :,"); l=n.lower()
    if re.search(r"fipresci|critics|netpac|metro media|presented|short|jury special citation for|humanitarian|television|media award",l): return None
    if a=="sundance":
        n=re.sub(r"^The winner of (the|an?) ","",n,flags=re.I); w=re.sub(r"\s+(award )?(was|went to).*$","",who,flags=re.I); w=re.sub(r",? presented by.*$","",w,flags=re.I)
        if re.match(DIV,w.lower()): n+=": "+w.split(" – ")[0]
        n=re.sub(r"(,? presented by.*|^\d{4} )","",n,flags=re.I).replace(" Competition","")
    if a=="tiff":
        if l=="winner": n="People's Choice Award"
        n=re.sub(r"^(\d)(nd|rd|th) place",r"People's Choice Award, \1\2 Place",n)
        n=n.replace("People's Choice Award First","People's Choice Award, First").replace("People's Choice Award Second","People's Choice Award, Second")
    if a in("venice","berlin") : n=n.replace("Best Actress (assigned, but not Volpi Cup)","Best Actress")
    return n[:1].upper()+n[1:]
def unlist(l): return re.sub(r"^\s*[*#:;]+\s*","",l)
def plainlabel(m): return m[1]+m[2].replace("''","")+": "
def festival(a,t):
    t=clean(t)
    # the prize's own name is often in italics, and the marks sometimes slip
    t=re.sub(r"^(\s*[*:#]+\s*)((?:\[\[[^\]\n]*\]\]|[^\n:\[\]'])+)'':\s*(\[\[[^\]\n]+\]\]'')",r"\1\2: ''\3",t,flags=re.M)
    t=re.sub(r"^(\s*[*:#]+\s*)([^\n:]{0,120}?(?:Palme d'Or|Golden (?:Lion|Bear|Palm)|Grand Prix)[^\n:]{0,60}?)[ \t]*:[ \t]*",plainlabel,t,flags=re.M)
    learn(t); prizes=[];comp=[]
    for path,b in sections(t):
        p=[x for x in path if x]; last=p[-1] if p else ""; whole=" / ".join(p)
        ts,rest=tables(b)
        aw=re.search(r"\bawards?\b|winners|prizes|palmar",whole)
        if a in("cannes","venice","berlin"):
            if OTHER.search(last) or any(OTHER.search(x) for x in p[:-1]): continue
        elif re.search(r"jur(y|ies|ors) *$|jury members|references|acquisitions|short|see also|external|notes|tribute|top ten|series award",last): continue
        if aw and not re.search(r"competition$",last if a=="sundance" else "x"):
            under=""
            sub=last if a=="sundance" and not re.fullmatch(r"(the )?((20|19)\d\d )?(sundance )?(film festival )?(award winners|awards|winners|award winning films)",last) else ""
            for l in rest.split("\n"):
                if not re.match(r"^\s*[*:#]",l) and not films(l)[0]: 
                    if a=="sundance" and l.strip().startswith("'''"): sub=plain(l).lower()
                    continue
                f,_=films(l); s=unlist(l)
                if not f:  # a title that wasn't set in italics
                    m=re.match(r"^(.*?)(?::|\s[–—-]\s)(.*)$",re.sub(r"\[\[[^\]]*\]\]",lambda k:k[0].replace(":","\x01"),s))
                    k=LINK.search(m[2].replace("\x01",":")) if m else None
                    if k and re.search(r"golden|palme|grand|prize|lion|bear",plain(m[1]).lower()) and " for " not in m[2]:
                        prizes.append((plain(m[1].replace("\x01",":")),k[1].strip(),(k[2] or k[1]).replace("''","").strip(),"",True)); continue
                if not f: 
                    if len(plain(l))<90: under=plain(l)
                    continue
                m=re.match(r"^(.*?)\s*(?::|\s[–—-]\s|–|—)\s*(.*)$",re.sub(r"\[\[[^\]]*\]\]|''+",lambda k:k[0].replace(":","\x01").replace("–","\x02").replace(" - ","\x03"),s))
                name=who=""
                if m and not films(m[1].replace("\x01",":"))[0]:
                    name=plain(m[1].replace("\x01",":").replace("\x02","–").replace("\x03"," - ")); r=m[2].replace("\x01",":").replace("\x02","–").replace("\x03"," - ")
                    w=re.split(r"''",r)[0]; who=re.sub(r"\s+(for|in)$","",plain(w))
                elif l.strip().startswith("**") and under: 
                    name=under; who=re.sub(r"\s+(for|in)$","",plain(re.split(r"''",s)[0]))
                if not name or len(name)>90 or re.search(r"short",name.lower()): continue
                if sub and a=="sundance": name=sub.title()+": "+name
                prizes.append((name,f[0][0],f[0][1],who[:90],True))
            for tb in ts:
                for attr,row in cells(tb):
                    if len(row)<2 or all(c[0] for c in row): continue
                    n=plain(row[0][2]); k=[c for c in row[1:] if films(c[2])[0]]
                    if n and k and len(n)<90 and not re.search("short",n.lower()):
                        f=films(k[0][2])[0][0]; prizes.append((n,f[0],f[1],"",True))
            continue
        ok=COMP.search(last) if a!="sundance" else re.search(r"(dramatic|documentary)( film)?( competition|$)|documentary premieres$^",last)
        if a=="tiff": ok=last=="platform"
        if ok and not re.search("short|jur",last) and not aw:
            label="In Competition" if a not in("sundance","tiff") else last.title().replace("U.s.","U.S.")
            for tb in ts:
                for attr,row in cells(tb):
                    if all(c[0] for c in row) and len(row)>1: continue
                    for c in row[:2]:
                        f=films(c[2])[0]
                        if f: comp.append((label,f[0][0],f[0][1],"",False)); break
            for l in rest.split("\n"):
                if re.match(r"^\s*[*#]",l):
                    f=films(l)[0]
                    if f: comp.append((label,f[0][0],f[0][1],"",False))
    prizes=[(prize(a,n,w),t,x,"" if a=="sundance" and re.match(DIV,w.lower()) else w,z) for n,t,x,w,z in prizes]
    prizes=[p for p in prizes if p[0]]
    out=[];seen=set()
    for r in prizes+comp:
        k=(r[0],r[1],r[3])
        if k not in seen: seen.add(k); out.append(r)
    return out
