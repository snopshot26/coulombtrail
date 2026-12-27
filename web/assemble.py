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
with zipfile.ZipFile(docs / 'sample.zip', 'w', zipfile.ZIP_DEFLATED) as archive:
    for name in ['before.csv', 'after.csv']:
        archive.write(folder / name, name)
