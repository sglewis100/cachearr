import json,re,time,urllib.parse,urllib.request
def api(**k):
    time.sleep(1); k.update(format="json",formatversion="2",maxlag="5")
    u="https://en.wikipedia.org/w/api.php?"+urllib.parse.urlencode(k)
    return json.loads(urllib.request.urlopen(urllib.request.Request(u,headers={"User-Agent":"Cachearr (https://github.com/sglewis100/cachearr)"}),timeout=25).read())
