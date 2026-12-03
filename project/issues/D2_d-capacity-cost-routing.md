번호: D2
제목: routing: 가능한 인스턴스 가운데 capacity 손실(marginal capacity cost)이 가장 작은 곳
종류: 결정
상태: 작업중
상위: -
관련: Q1, Q2, B3, D1
근거: research/2026-12-02_routing-capacity (q2~q5)
관련 페이지: -
갱신: 2026-12-03

## 배경
사용자 구상(2026-12-02): dispatch했을 때 클러스터가 잃는 capacity를 최소로, affinity는 최대로. capacity의 정의는 feasibility 판정에서 나와야 하고, 휴리스틱 가중치는 피한다.

## 지금까지 알게 된 것
- 조사 결론: affinity는 capacity 손실의 한 원인(판정선을 내림)이라 두 항을 따로 두지 않고 손실 하나로 합칠 수 있다(q4).
- 문헌과의 차별점은 capacity 정의의 두 성질에서 나와야 한다: P1 인스턴스 capacity가 가장 빡빡한 budget에 따라 바뀜, P2 앞으로 올 클래스 구성 기준의 손실(q3). 미래 용량 보존 자체는 PolyServe·llm-d·FGD에 있다.
- LMetric(OSDI '26, P-token × batch 크기)·Mooncake(자기 TTFT 최소)와 다른 점은 자기 비용이 아니라 남에게 지우는 비용을 본다는 것; 결정이 달라지는 경우는 좁다(q5).
- 남는 가정: 남겨 둔 용량을 앞으로 올 수요가 실제로 쓴다(q4 G1).

## 다음에 할 일
- capacity 단위 후보(q2의 후보 1~4)를 사용자와 정한다.
- 시뮬레이터 비교의 사전 기록: 같은 클래스 수 정렬 / 이력 우선 / LMetric 식 / capacity 손실 최소, 판정 5 끔, 70B·8B, 함대 크기 여럿.

## 결정 기록
- 2026-12-03 티켓 생성(Claude, 사용자의 연구 노트 방식 결정에 따라).
