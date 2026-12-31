# Awards

These scripts make `internal/lists/awards.json.gz`: who was nominated for ten awards and festivals, and who won. It holds facts and TMDB numbers only, taken from Wikipedia's page for each year and matched to TMDB through Wikidata. Cachearr itself never asks either of them.

Run them in an empty folder, with Python 3.9 or later:

```bash
mkdir -p aw && python3 /path/to/tools/awards/get.py
python3 /path/to/tools/awards/build.py
python3 /path/to/tools/awards/pack.py /path/to/internal/lists/awards.json.gz
```

1. `get.py` fetches the pages, one a second, and keeps them in `aw`. Delete the pages of the latest years to get them again.
2. `build.py` reads the pages and finds each title's TMDB number. It stops when Wikidata asks it to wait. Run it again to go on. `build.py read` only reads the pages.
3. `pack.py` writes the file, and lists what looks odd: films from the wrong year, and winners without a TMDB number.

Then run `go test ./internal/api -run Awards`, which checks a known winner of each award.
