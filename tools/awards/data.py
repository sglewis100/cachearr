"""One question at a time, a pause between, and it stops when told to wait."""
import json,sys,time,urllib.parse,urllib.request,urllib.error
UA="Cachearr (https://github.com/sglewis100/cachearr)"
def ask(s):
    time.sleep(8)
    try: r=urllib.request.urlopen(urllib.request.Request("https://query.wikidata.org/sparql?format=json&query="+urllib.parse.quote(s),headers={"User-Agent":UA}),timeout=58)
    except urllib.error.HTTPError as e:
        if e.code==429: print("WAIT",e.headers.get("Retry-After"),e.read()[:200]); sys.exit(9)
        return [{"error":str(e.code)}]
    except Exception as e: return [{"error":str(e)[:80]}]
    return [{k:v["value"].replace("http://www.wikidata.org/entity/","") for k,v in x.items()} for x in json.loads(r.read())["results"]["bindings"]]
