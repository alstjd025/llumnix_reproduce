번호: C1
제목: 판정 4 첫 부분이 받은 뒤 자라는 KV를 세지 않음
종류: 우려
상태: 열림
상위: Q2
관련: -
근거: 해설 태그 8-1·8-2; EXP-180; evidence.md §15(EXP-180)
관련 페이지: https://claude.ai/artifact/A415g5mWZT2kdjCD8GZaXM
갱신: 2026-12-08

## 배경
사용자 판단(2026-12-01): 지금 값만 쓰기로 한 설계(v0.61부터)의 결과이고 preemption 0이 목표는 아니므로 결함이 아니라 미확인으로 둔다. 문제는 preemption이 첫 토큰을 늦춰 SLO 위반을 만들 때다.

## 지금까지 알게 된 것
- 자료 조사만 trace(70B, v0.61, 2회)에서 preemption이 남고 admitted가 99에 못 미쳤다(evidence.md EXP-180 절).
- vLLM은 실행 중 요청이 block을 못 얻으면 가장 나중에 받은 요청부터 preemption한다(태그 8-2에서 확인).

- 2026-12-08 SIM-10 진단(v0.7-alpha): 나타남. KV 판정이 사실상 지금 쥔 양 판정뿐이라 KV 95 %+ 표본 24.64 % 대 v0.62 0.76 %, preemption 1,542회 대 16회. admitted 하락 직접 몫은 3.5 % 이하. 근거: diagnosis.md 원인 4.

## 다음에 할 일
- Q2의 'KV 경계를 정교하게'에서 함께 다룬다.

## 결정 기록
- 2026-12-03 티켓 생성(Claude, 사용자의 연구 노트 방식 결정에 따라).
