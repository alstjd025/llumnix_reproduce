# FluidServe v0.10 — Llumnix에서 분리한 독립 admission·routing proxy (2026-12-21 사용자가 이름을 정함, 개발 중)

**무엇인가**: FluidServe를 Llumnix fork에서 떼어 내, 수정하지 않은 vLLM 0.34 엔진 앞에 서는 독립 proxy로 다시 구현한 버전(결정 티켓 D4).
저장소 `/home/nxclab/FluidServe`(GitHub `alstjd025/FluidServe`). 결정 로직은 v0.7-alpha-6에서 출발한다. 설계 페이지 https://claude.ai/artifact/VrMt41ErTdMbezSBikFDCP.
성능에 영향을 줄 수 있는 모든 설정(엔진 인자, proxy 설정, 결정 코어 상수, 시뮬레이터 설정)은 FluidServe `docs/settings-log.md`에 출처와 함께 기록한다.

## 단계 (같은 버전 안에서 구현이 바뀔 때마다 번호를 붙인다, 2026-12-14 규칙)

| 단계 | 커밋 (FluidServe) | 무엇이 바뀌었나 | 확인 |
|---|---|---|---|
| **v0.10-alpha-1** | `c68613a` (main) | v0.7-alpha-6의 결정 경로를 Llumnix 없이 `pkg/core`로 옮김. 엔진 상태는 Llumnix 형식 그대로 받는 "지금 방식(compatible)". proxy 데이터 경로와 연결 | 시뮬레이터 녹화 두 개에서 결정 1,872,907 + 264,305개 전부 v0.7-alpha-6과 같음(`docs/p1-equivalence.md`) |
| **v0.10-alpha-2** | `p2-observed` `b8c7250` (main `4fdd663`에 합침) | 엔진 상태를 stock vLLM에서 보이는 정보와 proxy 기록으로 계산하는 "관찰 방식(observed)" 추가(규칙 16개, 실험 기록 SIM-20). 진단용 스위치(규칙별 적용, 평활 환산) 추가, 기본값은 꺼짐 | SIM-20: 같은 수집 주기에서는 v0.7-alpha-6과 결과가 같다. 100 ms 수집에서 8B가 달라지는 것은 v0.7-alpha-6 자체의 성질(arm F, G) |
| **v0.10-alpha-3** | `perf-base` `036d4b2` (main `4fdd663`) — **결함 있음, -4로 대체** | 결정을 바꾸지 않는 결정 비용 최적화(buffer 재사용, 정확한 memoisation, 공유 decode row) | 지금 방식 녹화 전체에서 결정 264,305개 같음, 관찰 방식에서 응답이 바이트 단위로 같음. 8B 관찰 방식 결정 시간 p99 21.98 → 9.96 ms(앞 600초, 1회) |
| **v0.10-alpha-4** | `perf-fix` `e4182be` (main `3d53b9c`, 진단 출력 `sim21-diag` 포함 `242b5d3`) | -3의 결함 수정: decoding 요청만 덧붙인 기준 궤적이 core 궤적의 step 배열을 자기 buffer로 가져가, 다음 덧붙이기에서 core의 prefill step 정보가 덮어써지던 것(`traj_append.go`). 엔진 상태를 100 ms마다 받을 때만 결정이 바뀌었음(8B, 시뮬레이션 1,896초부터). 성능 개선은 유지 | 결정 비용 최적화 전 binary와: 엔진 상태 100 ms 8B 녹화 전체(결정 1,992,711개, metrics 포함 모든 메시지) 같음, 500 ms 녹화 70B·8B 전체 같음, 관찰 방식 응답 바이트 단위로 같음. 회귀 테스트 `TestTrajBaseOperationsLeaveCoreIntact` 추가 |

## 엔진
stock vLLM 0.34.0, 인자는 `docs/settings-log.md` 1절. vLLM 0.12 + Llumnix 패치 위의 이전 버전들과는 엔진이 달라서, 실측 점수는 직접 비교하지 않는다.
