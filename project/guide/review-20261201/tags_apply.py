import re, sys, html as H
sys.path.insert(0,'/tmp/claude-3092/-home-nxclab-llumnix-reproduce/b0b225f9-4bb9-5e09-b1e7-0448acfb4194/scratchpad/tags')
from spec import T
P='/home/nxclab/llumnix_reproduce/project/guide/fluidserve-v0.62-guide.html'
h=open(P).read()
assert 'class="tg"' not in h, 'already tagged'
VOID={'br','img','hr','wbr'}
def balanced(seg):
    st=[]
    for m in re.finditer(r'<(/?)([a-zA-Z0-9]+)[^>]*?(/?)>',seg):
        close,name,selfc=m.group(1),m.group(2).lower(),m.group(3)
        if name in VOID or selfc: continue
        if close:
            if not st or st[-1]!=name: return False
            st.pop()
        else: st.append(name)
    return not st
# 1) CSS tokens and classes
h=h.replace("--ex:#3d5a99; --ex-soft:#eaeff9; --good:#1d7a45; --bad:#b03a2e;",
            "--ex:#3d5a99; --ex-soft:#eaeff9; --good:#1d7a45; --bad:#b03a2e; --tag:#8a2c7a; --tag-soft:#f7e8f3;",1)
n=h.count("--ex:#9db4ec; --ex-soft:#1d2638; --good:#5fc98a; --bad:#ef8a7e;")
assert n==2, n
h=h.replace("--ex:#9db4ec; --ex-soft:#1d2638; --good:#5fc98a; --bad:#ef8a7e;",
            "--ex:#9db4ec; --ex-soft:#1d2638; --good:#5fc98a; --bad:#ef8a7e; --tag:#e7a1d9; --tag-soft:#33202f;")
css='''
/* review tags: a pill before the sentence under review, the sentence on a soft tint; resolved tags turn green */
.tg{display:inline-block;font-family:var(--f-mono);font-size:12px;line-height:1.5;font-weight:500;padding:0 7px;margin-right:5px;
  background:var(--tag);color:var(--surface);text-decoration:none;white-space:nowrap;scroll-margin-top:24px;vertical-align:baseline}
.tg:hover,.tg:focus-visible{filter:brightness(1.12)}
.tg.done{background:var(--good)}
mark.tgm{background:var(--tag-soft);color:inherit;padding:0 1px;-webkit-box-decoration-break:clone;box-decoration-break:clone}
.tagrule{background:var(--tag-soft);border-left:3px solid var(--tag);padding:10px 14px;margin:14px 0;font-size:15px}
.tagrule b{color:var(--tag)}
.tagrule ul{margin:6px 0}
td.tid{white-space:nowrap;font-family:var(--f-mono)}
td.tid a{color:var(--tag);font-weight:600}
td.tst{white-space:nowrap}
tr:target td{background:var(--tag-soft)}
'''
h=h.replace("html{scroll-behavior:smooth}", css.strip()+"\nhtml{scroll-behavior:smooth}",1)
# 2) inline chips + marks
marked=0; chiponly=[]
for tid,ty,s,e,summ in T:
    assert h.count(s)==1,(tid,'count',h.count(s))
    i=h.index(s)
    j=(h.index(e,i)+len(e)) if e else i+len(s)
    seg=h[i:j]
    chip=f'<a class="tg" id="t{tid}" href="#tag-{tid}" title="{H.escape(summ,quote=True)}">! {tid} {ty}</a>'
    if balanced(seg):
        h=h[:i]+chip+'<mark class="tgm">'+seg+'</mark>'+h[j:]; marked+=1
    else:
        h=h[:i]+chip+h[i:]; chiponly.append(tid)
# 3) index section before section 4
from collections import Counter
cnt=Counter(t[1] for t in T)
rows=''.join(f'<tr id="tag-{tid}"><td class="tid"><a href="#t{tid}">{tid}</a></td><td>{ty}</td><td>{H.escape(summ)}</td><td class="tst">열림</td></tr>\n' for tid,ty,s,e,summ in T)
sec=f'''<section id="tags">
<h2>검토 태그 (4~10절, 2026-12-01)</h2>
<p>4~10절에서 코드 검토 중에 우려를 적은 곳, 사용자 질문에 답하면서 열린 질문이 남은 곳에 표지를 붙였습니다. 본문은 그대로 두고 표지와 옅은 배경만 더했습니다. 하나씩 같이 정리하려는 목록입니다.</p>
<div class="tagrule">
<b>표지 읽는 법</b>
<ul>
<li><a class="tg" href="#tags" tabindex="-1">! 6-4 불일치</a> 문장 앞의 분홍 표지와 옅은 분홍 배경이 검토할 곳입니다. 표지를 누르면 아래 목록의 그 줄로, 목록의 번호를 누르면 본문의 그 자리로 갑니다.</li>
<li><b>번호</b>: 절 번호-순번입니다. 6-4는 6절의 넷째 태그입니다.</li>
<li><b>종류</b> 네 가지: <b>결함</b> 코드가 의도와 다르게 동작하거나 틀린 값을 낼 수 있는 곳 · <b>불일치</b> 판정끼리, 또는 판정과 채점 규칙이 정의·시점·범위를 다르게 쓰는 곳 · <b>미확인</b> 추론만 있고 재거나 대조하지 않은 곳 · <b>결정</b> 설계를 정해야 하는 곳(아이디어 포함).</li>
<li><b>상태</b>: 열림 → 해결. 해결하면 이 목록의 상태 칸에 결론 한 줄과 날짜를 적고, 본문 표지를 초록 <a class="tg done" href="#tags" tabindex="-1">✓ 6-4</a>로 바꿉니다. 본문의 설명이 바뀌어야 하면 그때 함께 고칩니다.</li>
<li><b>댓글</b>: 표지가 붙은 문장에 댓글을 다실 때 첫머리에 번호를 적어 주세요(예: "6-4: …"). 대화에서 "댓글 확인"이라고 하시면 읽어서 이 목록에 반영합니다.</li>
</ul>
</div>
<p>지금 {len(T)}개입니다: 결함 {cnt["결함"]}, 불일치 {cnt["불일치"]}, 미확인 {cnt["미확인"]}, 결정 {cnt["결정"]}. 같은 문제가 여러 절에 걸칠 때는 가장 자세히 설명한 곳 하나에만 붙였습니다.</p>
<div class="tbl"><table>
<thead><tr><th>번호</th><th>종류</th><th>내용</th><th>상태</th></tr></thead>
<tbody>
{rows}</tbody></table></div>
</section>

'''
k=h.index('<section id="path">')
h=h[:k]+sec+h[k:]
# 4) TOC entry
h=h.replace('    <li><a href="#path">4. 요청 하나가 거치는 경로</a></li>',
            f'    <li><a href="#tags">검토 태그 ({len(T)})</a></li>\n    <li><a href="#path">4. 요청 하나가 거치는 경로</a></li>',1)
open(P,'w').write(h)
print('tags',len(T),'marked',marked,'chip only',chiponly, cnt)
