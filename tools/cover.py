"""Render the synthetic 10 kHz CSV example from its JSON report. Requires Pillow and DejaVu."""
import json
from PIL import Image, ImageDraw, ImageFont
from pathlib import Path
import sys

data = json.loads(Path(sys.argv[1]).read_text())
ink, dim, mint, amber = '#eaf7f4', '#97b9ba', '#47efd2', '#ffc261'
frames = []
for step in range(31):
    im = Image.new('RGB',(1000,400),'#08171d')
    d = ImageDraw.Draw(im)
    def text(x,y,s,c=ink,size=17,bold=False):
        face = 'DejaVuSans-Bold.ttf' if bold else 'DejaVuSansMono.ttf'
        d.text((x,y),s,c,ImageFont.truetype(face,size))
    text(36,25,'CoulombTrail',size=31,bold=True)
    text(803,39,'10 kHz   /   10 s',dim,15)
    right = 195 + int(754*step/30)
    for row, key in enumerate(['before','after']):
        series = data[key]
        y = 185 + row*113
        text(38,y-69,key.upper(),dim,15)
        text(36,y-44,f"{series['mean_ua']:.0f} µA",ink,31,True)
        for i in range(21):
            x = 195+round(i*37.7)
            d.line((x,y-91,x,y),'#183239')
        for i in range(4):
            d.line((195,y-i*30,949,y-i*30),'#183239')
        d.line((195,y,949,y), '#467078',2)
        for t,low,high,avg in series['overview']:
            if high < 100: continue
            x=195+round(t*75.4)
            hue = mint if high>2000 else amber
            if step and x > right: hue='#405458'
            d.line((x,y,x,y-round(87*high/4003)),hue,3)
        if step: d.line((right,y-91,right,y),ink,1)
    for i in range(6): text(187+int(i*150.8),307,str(i*2)+'s',dim,13)
    d.rectangle((0,342,1000,400),'#11282d')
    text(36,359,'+2 µA',amber,20,True)
    text(143,361,'1 µC every 500 ms',amber,17)
    text(670,361,'Same background current',mint,17)
    frames.append(im)
frames[0].save('assets/current.gif', save_all=True,append_images=frames[1:],loop=0,duration=[1250]+[90]*29+[1600])
