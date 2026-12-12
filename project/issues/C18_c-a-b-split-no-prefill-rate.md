번호: C18
제목: prefill 간섭(판정 A)과 decode 속도(판정 B)를 나눠서, prefill 유입 속도를 제한하는 판정이 없음
종류: 우려
상태: 해결
상위: D3
관련: C5, C15, C19, D3
근거: project/research/2026-12-08_v07a-diagnosis/diagnosis.md; 2026-12-09 사용자와의 대화(질문 1~8); 해설 v0.7-alpha 20절
관련 페이지: https://claude.ai/artifact/QKbp1KoaDAinVFWQFYdqsX
갱신: 2026-12-12

## 배경
v0.7-alpha는 같은 요청의 토큰 흐름을 늦추는 두 원인을 판정 A(한 번 생기는 지연 ≤ 쌓인 여유)와 판정 B(prefill step을 뺀 decode step 평균 ≤ 명목 TBT)로 나눴다. 사용자 질문(2026-12-09): 둘 다 결국 decode 속도인데 왜 나눴나.

## 지금까지 알게 된 것
- 나눈 결과 (1) 판정 B는 prefill step을 빼고 평균을 내므로 prefill이 얼마나 자주 들어오는지를 아무 판정도 제한하지 않고, (2) 늦은 요청을 빼는 규칙이 판정 A에만 있다. v0.62는 판정 1(prefill을 h step에 나눠 넣은 평균 step 시간 ≤ 가장 빡빡한 명목 budget)이 처리 중 요청의 늦음과 무관하게 인스턴스 전체의 prefill 유입 속도를 제한했다. SIM-10 sim10d1의 admitted 하락 주원인(diagnosis.md 원인 1)과 같은 뿌리.

- 2026-12-09~10 사용자 결정으로 A와 B를 하나로 합쳤다: 판정 M(SIM-11, `995ca38`)을 거쳐 slack-now 판정 N(SIM-13, `502b0f1`)으로. 판정 N은 처리 중 요청마다 "q가 더하는 prefill 지연을 지금 여유가 덮는가"와 "지금 step 시간이 필요 속도 이하인가"를 함께 보므로, prefill 유입이 여유를 넘으면 받지 않는다.

## 다음에 할 일
- 없음(slack-now를 채택하지 않으면 다시 연다).

## 결정 기록
- 2026-12-09 티켓 생성(Claude, 사용자 질문에 답하며 코드와 SIM-10 결정 기록을 다시 보다가 찾음).
- 2026-12-12 티켓 정리(사용자 지시 "티켓 정리하고"): slack-now가 이 문제를 다루므로 해결로 바꿈(Claude). slack-now는 아직 비교 모드이고 채택은 사용자 결정.
