# FluidServe v0.10 — Llumnix에서 분리한 독립 admission·routing proxy (2026-12-21 사용자가 이름을 정함, 개발 중)

**무엇인가**: FluidServe를 Llumnix fork에서 떼어 내, 수정하지 않은 vLLM 0.34 엔진 앞에 서는 독립 proxy로 다시 구현한 버전(결정 티켓 D4).
저장소 `/home/nxclab/FluidServe`(GitHub `alstjd025/FluidServe`). 결정 로직은 v0.7-alpha-6에서 출발한다. 설계 페이지 https://claude.ai/artifact/VrMt41ErTdMbezSBikFDCP.
성능에 영향을 줄 수 있는 모든 설정(엔진 인자, proxy 설정, 결정 코어 상수, 시뮬레이터 설정)은 FluidServe `docs/settings-log.md`에 출처와 함께 기록한다.

## 단계 (같은 버전 안에서 구현이 바뀔 때마다 번호를 붙인다, 2026-12-14 규칙)

| 단계 | 커밋 (FluidServe) | 무엇이 바뀌었나 | 확인 |
|---|---|---|---|
| **v0.10-alpha-1** | `c68613a` (main) | v0.7-alpha-6의 결정 경로를 Llumnix 없이 `pkg/core`로 옮김. 엔진 상태는 Llumnix 형식 그대로 받는 "지금 방식(compatible)". proxy 데이터 경로와 연결 | 시뮬레이터 녹화 두 개에서 결정 1,872,907 + 264,305개 전부 v0.7-alpha-6과 같음(`docs/p1-equivalence.md`) |
| **v0.10-alpha-2** | 브랜치 `p2-observed` `a9b8362` (main에 아직 안 합침) | 엔진 상태를 stock vLLM에서 보이는 정보와 proxy 기록으로 계산하는 "관찰 방식(observed)" 추가(규칙 16개, 실험 기록 SIM-20) | SIM-20: 70B는 v0.7-alpha-6과 지표마다 차이 없음, 8B는 6개 지표가 "다르다(잠정)". 원인 분석 중 |

## 엔진
stock vLLM 0.34.0, 인자는 `docs/settings-log.md` 1절. vLLM 0.12 + Llumnix 패치 위의 이전 버전들과는 엔진이 달라서, 실측 점수는 직접 비교하지 않는다.
