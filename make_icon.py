"""Generate multi-resolution ICO and a Go-compatible Windows COFF resource."""
from PIL import Image, ImageDraw
from pathlib import Path
import struct, io
sizes=(16,20,24,28,32,36,40,48,56,64,72,80,96,128,256)
images=[]
for n in sizes:
    im=Image.new('RGBA',(1024,1024)); d=ImageDraw.Draw(im)
    d.rounded_rectangle((40,40,984,984),radius=220,fill='#142b36',outline='#397b77',width=35)
    d.polygon([(575,130),(258,560),(472,560),(420,895),(777,427),(551,427)],fill='#63efd0')
    im=im.resize((n,n),Image.Resampling.LANCZOS); b=io.BytesIO(); im.save(b,format='PNG'); images.append(b.getvalue())
N=len(sizes); ico=bytearray(struct.pack('<HHH',0,1,N)); pos=6+16*N
for n,b in zip(sizes,images):
    ico.extend(struct.pack('<BBBBHHII',n%256,n%256,0,0,1,32,len(b),pos));pos+=len(b)
Path('icon.ico').write_bytes(ico+b''.join(images))
group=struct.pack('<HHH',0,1,N)+b''.join(struct.pack('<BBBBHHIH',n%256,n%256,0,0,1,32,len(b),i+1) for i,(n,b) in enumerate(zip(sizes,images)))
# resource tree: RT_ICON (3), RT_GROUP_ICON (14); each leaf has language 1033
r=bytearray(); rel=[]
def reserve(n):
    i=len(r);r.extend(b'\0'*n);return i
def pack_at(i,fmt,*v):struct.pack_into(fmt,r,i,*v)
def directory(n):
    i=reserve(16+8*n);pack_at(i+14,'<H',n);return i
def entry(d,i,id,target,sub=True):pack_at(d+16+8*i,'<II',id,target|(0x80000000 if sub else 0))
root=directory(2);icons=directory(N);groups=directory(1);entry(root,0,3,icons);entry(root,1,14,groups)
for i,b in enumerate(images+[group]):
    lang=directory(1);leaf=reserve(16);entry(icons if i<N else groups,i if i<N else 0,i+1 if i<N else 1,lang);entry(lang,0,1033,leaf,False)
    # COFF relocation addend must be the offset within .rsrc, not a symbol value.
    data=reserve(len(b));r[data:data+len(b)]=b;reserve((-len(r))%4);pack_at(leaf,'<IIII',data,len(b),0,0);rel.append(struct.pack('<IIH',leaf,0,3))
# AMD64 COFF section with ADDR32NB relocations to section symbol, using raw addends.
rawptr=60;relptr=rawptr+len(r);symptr=relptr+10*len(rel)
header=struct.pack('<HHIIIHH',0x8664,1,0,symptr,1,0,0)
section=struct.pack('<8sIIIIIIHHI',b'.rsrc\0\0\0',0,0,len(r),rawptr,relptr,0,len(rel),0,0x40300040)
symbol=struct.pack('<8sIhHBB',b'.rsrc\0\0\0',0,1,0,3,0)
Path('icon_windows_amd64.syso').write_bytes(header+section+r+b''.join(rel)+symbol+struct.pack('<I',4))
