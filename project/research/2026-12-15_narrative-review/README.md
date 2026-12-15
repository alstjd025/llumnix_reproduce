# 2026-12-15 네러티브 검토 (PPT·ATC 리비전용)

사용자 질문(2026-12-15): FluidServe v0.7-alpha-6의 파라미터, 그리고 다음 네러티브를 우리가 주장할 수 있는지.
1. 기존 시스템은 과잉 반응한다(over-reject / over-admit)
2. 근본 원인은 workload heterogeneity
3. 하이퍼파라미터 의존과 튜닝의 어려움 (3.1 파라미터 종류, 3.2 latency 보수 예측의 이유, 3.3 과다 provisioning, 3.4 KV 병목과 batch 병목)
4. SLO를 보지 않는 load balancer를 어떻게 다룰지
5. routing이 쓸 수 있는 capacity를 정한다
6. 계층적 문제 분류
7. v0.7-alpha-6 설계를 세 꼭지로
8. "algorithm"인가 "system"인가

세 에이전트가 따로 검토했고, 원문을 그대로 둔다(영어·한국어 섞임, 수치는 evidence.md와 실험 파일에서 옮긴 것).
- `A-narrative-and-data.md` — Notion에 사용자가 이미 쓴 서사(인용)와 주장별 기존 데이터 목록, 빈 곳
- `B-taxonomy.md` — 아홉 시스템 22개 변형의 분류 체계 세 가지(추천: 네 축 A 판정 / B 병목 / C 이질성 / D 배치), 과잉 수용·과잉 거절 표, 파라미터 계열 F1~F6, 보수적 예측의 이유 16가지
- `C-reviewer-critique.md` — 리뷰어 관점의 주장별 비판과 v0.7-alpha-6이 지금 무엇을 뒷받침하지 못하는지, 세 꼭지 framing 두 가지, 용어, 위험 다섯 가지

종합 답은 그날 대화에서 사용자에게 보고했다. 수치를 논문에 쓰려면 evidence.md의 해당 행을 다시 확인한다.
