번호: X1
제목: SIM-09: v0.62에서 판정 5만 끈 비교
종류: 실험
상태: 해결
상위: Q2
관련: D1, C2
근거: evidence.md §18; experiments/SIM-09_v062-without-usage-threshold.md
관련 페이지: https://claude.ai/artifact/A415g5mWZT2kdjCD8GZaXM
갱신: 2026-12-04

## 배경
판정 5가 무엇을 바꾸는지 다른 것을 고정하고 잰 첫 비교(시뮬레이션, 결정론 1회씩, 7개 조건).

## 지금까지 알게 된 것
- 8B 표준·절반에서 판정 5는 모든 도착과 token goodput을 올리고, 70B 섞인 trace와 8B 더 빡빡한 budget에서는 구성만 바꾼다. admitted·preemption은 방향이 일정하지 않다. 값은 evidence.md §18.
- 판정 5를 끄면 8B 표준·절반에서 PolyServe 실측과 비슷한 수준이 된다.

## 다음에 할 일
- 없음(해설 태그 9-11은 이 티켓으로 결론이 나면 해결로 바꾼다).

## 결정 기록
- 2026-12-03 티켓 생성(Claude, 사용자의 연구 노트 방식 결정에 따라).
