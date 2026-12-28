"""Add the optional Wasm file picker to the otherwise offline report."""
from pathlib import Path
import shutil
import sys
import zipfile

page, folder = map(Path, sys.argv[1:])
docs = Path('docs')
html = page.read_text(encoding='utf-8')
assert html.count('<!--CSV_TOOL-->') == 1
picker = Path('web/picker.html').read_text(encoding='utf-8')
(docs / 'index.html').write_text(html.replace('<!--CSV_TOOL-->', picker), encoding='utf-8')
shutil.copyfile(page, docs / 'example.html')
with zipfile.ZipFile(docs / 'sample.zip', 'w') as archive:
    for name in ['before.csv', 'after.csv']:
        # Keep the example reproducible across local and CI clocks and umasks.
        entry = zipfile.ZipInfo(name)
        entry.create_system = 3
        entry.external_attr = 0o100644 << 16
        archive.writestr(entry, (folder / name).read_bytes(), zipfile.ZIP_DEFLATED)
