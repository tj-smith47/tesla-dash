"""Loads Overture Maps places into the site's database.

Overture lists far more businesses than OpenStreetMap. The whole table is
rebuilt beside the live one and swapped in at the end, so search keeps
working during a load and a failed load changes nothing.
"""
import os
import sys
import time

import psycopg
from overturemaps import core

# The areas to load, as west,south,east,north boxes separated by semicolons.
# Boxes must not overlap, or places repeat. Washington, Oregon and Idaho
# would be "-124.9,41.9,-111.0,49.0".
BOXES = os.environ.get("PLACES_BOXES") or sys.exit("set PLACES_BOXES to the areas to load, as west,south,east,north boxes separated by semicolons")
MIN_CONFIDENCE = float(os.environ.get("PLACES_MIN_CONFIDENCE", "0.5"))
COLUMNS = ("id", "name", "search", "category", "address", "city", "region", "phone", "website", "confidence", "lat", "lon")


def norm(text):
    """Lower case, apostrophes dropped, other punctuation to spaces. The
    site normalizes what is typed the same way (norm in places.go)."""
    out = []
    for ch in text.lower():
        if ch in "'\u2019`":
            continue
        out.append(ch if ch.isalnum() else " ")
    return " ".join("".join(out).split())


assert norm("Tony\u2019s  Tacos & Bar") == "tonys tacos bar"


def first(values):
    return values[0] if values else ""


def rows(batch):
    for p in batch.to_pylist():
        name = ((p.get("names") or {}).get("primary") or "").strip()
        if not name or (p.get("confidence") or 0) < MIN_CONFIDENCE or p.get("operating_status") not in (None, "open"):
            continue
        tax = p.get("taxonomy") or {}
        category = tax.get("primary") or p.get("basic_category") or ""
        brand = (((p.get("brand") or {}).get("names") or {}).get("primary")) or ""
        address = first(p.get("addresses")) or {}
        box = p["bbox"]
        yield (
            p["id"], name,
            norm(" ".join([name, brand, category, *(tax.get("hierarchy") or [])])),
            category.replace("_", " "),
            address.get("freeform") or "", address.get("locality") or "",
            (address.get("region") or "").split("-")[-1],
            first(p.get("phones")) or "", first(p.get("websites")) or "",
            p.get("confidence") or 0, box["ymin"], box["xmin"],
        )


def main():
    stamp = int(time.time())
    with psycopg.connect(os.environ["DATABASE_URL"], autocommit=True) as db:
        db.execute("CREATE EXTENSION IF NOT EXISTS pg_trgm")
        db.execute("DROP TABLE IF EXISTS businesses_new")
        db.execute("""CREATE TABLE businesses_new (
            id text NOT NULL, name text NOT NULL, search text NOT NULL, category text NOT NULL,
            address text NOT NULL, city text NOT NULL, region text NOT NULL, phone text NOT NULL,
            website text NOT NULL, confidence real NOT NULL, lat double precision NOT NULL, lon double precision NOT NULL)""")
        total = 0
        for box in BOXES.split(";"):
            reader = core.record_batch_reader("place", tuple(float(v) for v in box.split(",")))
            with db.cursor() as cur, cur.copy(f"COPY businesses_new ({', '.join(COLUMNS)}) FROM STDIN") as copy:
                for batch in reader:
                    for row in rows(batch):
                        copy.write_row(row)
                        total += 1
            print(f"{box}: {total} places so far", flush=True)
        old = 0
        # The table about to be replaced must be one this loader made. The
        # site keeps the owner's saved places in a table of its own.
        if db.execute("SELECT to_regclass('businesses')").fetchone()[0] and not db.execute(
                "SELECT 1 FROM information_schema.columns WHERE table_name = 'businesses' AND column_name = 'search'").fetchone():
            db.execute("DROP TABLE businesses_new")
            sys.exit("a table named businesses exists that this loader did not make; leaving it alone")
        if db.execute("SELECT to_regclass('businesses')").fetchone()[0]:
            old = db.execute("SELECT count(*) FROM businesses").fetchone()[0]
        # A download that came back short must not replace a good table.
        if total == 0 or total < old // 2:
            db.execute("DROP TABLE businesses_new")
            sys.exit(f"loaded {total} places against {old} in use; keeping the old table")
        db.execute(f"CREATE INDEX businesses_search_{stamp} ON businesses_new USING gin (search gin_trgm_ops)")
        db.execute(f"CREATE INDEX businesses_at_{stamp} ON businesses_new (lat, lon)")
        db.execute("ANALYZE businesses_new")
        with db.transaction():
            db.execute("DROP TABLE IF EXISTS businesses")
            db.execute("ALTER TABLE businesses_new RENAME TO businesses")
        print(f"{total} places in use (was {old})", flush=True)


if __name__ == "__main__":
    main()
