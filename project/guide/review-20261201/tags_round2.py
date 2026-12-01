import re
P='/home/nxclab/llumnix_reproduce/project/guide/fluidserve-v0.62-guide.html'
h=open(P).read()
def R(a,b,n=1):
    global h
    c=h.count(a); assert c==n,(c,a[:90]); h=h.replace(a,b)
# stable ids on every tagged sentence (no structural change)
h,k=re.subn(r'(<a class="tg(?: done)?" id="t([\d-]+)"[^>]*>[^<]*</a>)<mark class="tgm">', r'\1<mark class="tgm" id="m\2">', h)
assert k==42, k
# 6-6: defect -> concern (new kind requested by the user)
R('>! 6-6 결함</a>','>! 6-6 우려</a>')
i=h.index('<tr id="tag-6-6">'); j=h.index('</tr>',i)
seg=h[i:j].replace('<td>결함</td>','<td>우려</td>',1).replace('<td class="tst">열림 · 답함</td>','<td class="tst">열림 · 우려로 바꿈</td>')
seg=seg.replace('순위 상관은 chat −0.087, swe −0.199, deepresearch 0.113으로 약했습니다. 이 trace에서는 prompt 길이로 출력 길이를 거의 알 수 없습니다.',
  '순위 상관은 chat −0.087, swe −0.199, deepresearch 0.113으로 약했습니다. 이 trace에서는 prompt 길이로 출력 길이를 거의 알 수 없습니다. <b>12-01 사용자 결정</b>: 결함이 아니라 "우려"(새 종류)로 둠.')
h=h[:i]+seg+h[j:]
# rule box: add the fifth kind
R('<b>결정</b> 설계를 정해야 하는 곳(아이디어 포함).</li>',
  '<b>결정</b> 설계를 정해야 하는 곳(아이디어 포함) · <b>우려</b> 결함은 아니지만 결과를 틀어지게 할 수 있어 기억해 둘 모델의 한계나 가정.</li>')
R('<li><b>댓글</b>: 표지가 붙은 문장에 댓글을 다실 때 첫머리에 번호를 적어 주세요(예: "6-4: …"). 대화에서 "댓글 확인"이라고 하시면 읽어서 이 목록에 반영합니다.</li>',
  '<li><b>댓글</b>: 표지가 붙은 문장에 댓글을 다실 때 첫머리에 번호를 적어 주세요(예: "6-4: …"). 대화에서 "댓글 확인"이라고 하시면 읽어서 이 목록에 반영합니다. 태그가 붙은 문장마다 고정 id(m6-4 같은)를 달아 두었고, 이후 수정은 태그 문장의 글자와 문단 구조를 바꾸지 않고 이 목록이나 문단 끝에 덧붙이는 방식으로 하므로 댓글 위치가 움직이지 않게 했습니다.</li>')
m=re.search(r'<p>지금 42개입니다: [^<]*</p>',h); assert m
h=h[:m.start()]+'<p>지금 42개입니다: 결함 5, 불일치 12, 미확인 14, 결정 10, 우려 1. 해결 1(8-2). 같은 문제가 여러 절에 걸칠 때는 가장 자세히 설명한 곳 하나에만 붙였습니다. 상태 칸의 "답함"은 사용자 댓글에 답을 적었다는 뜻이고, 결론이 나기 전까지는 열림입니다.</p>'+h[m.end():]
open(P,'w').write(h); print('ok')
