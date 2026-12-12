번호: B7
제목: 엔진 상태 보고가 실행 순서에 들어간 마지막 prompt chunk를 대기 prefill로 보여 주지 않음
종류: 결함
상태: 해결
상위: D3
관련: D3, C17, X2
근거: python/llumnix/llumnix/status_collector/vllm_v1/status_collector.py (running prefill 수집 함수); patches/vllm/vllm_v0.12.0.patch 529-531, 586-588; BLIS sim/llumnixstatus/status.go updateRunning; experiments/SIM-10_v07a-shadow-and-decide.md (확인 절)
관련 페이지: -
갱신: 2026-12-12

## 배경
SIM-10 1단계(70B 섞인 trace)에서 v0.7-alpha 궤적이 step 시간을 실제보다 짧게 예측했다(인스턴스 넷 가운데 셋이 약 14~15 %). 원인을 조사했다.

## 지금까지 알게 된 것
- vLLM V1은 chunk를 실행 순서에 넣는 순간(schedule) 그 요청의 계산한 토큰 수를 미리 올린다. Llumnix 상태 수집기 원본 코드에도 그 주석이 있다.
- 수집기는 running 요청의 남은 prefill을 "계산한 토큰 수 < prompt 길이"일 때만 센다. 방금 실행 순서에 넣은 토큰을 더해 주는 보정도 이 조건 안에 있다. 그래서 마지막 chunk(prompt가 chunk 하나보다 짧으면 첫 chunk가 곧 마지막 chunk)가 실행 순서에 들어간 요청은 남은 prefill 어디에도 잡히지 않는다.
- 엔진은 상태를 schedule 직후(AFTER_SCHEDULE), 그 batch를 실행하기 전에 보낸다(실측 vLLM 패치와 BLIS 모두). async scheduling에서는 실행 중인 앞 batch도 같은 상태다. 따라서 이 맹점은 시뮬레이터만이 아니라 실측 Llumnix + vLLM에도 있다.
- 시뮬레이터 확인(2026-12-08, 세 가지 독립 근거): (1) 원본 수집기 코드와 BLIS 이식 코드의 조건이 같다. (2) 실제 상태 기록에서 prefill 중인 요청 가운데 96 %가 이 상태였다(38,535 대 1,785, 상태 기록 시점마다 센 값). (3) 정책이 읽는 상태만으로도, 연속한 두 상태가 모두 "남은 prefill 0"이라고 보고한 직후의 step 가운데 decode만으로는 나올 수 없는 160 ms 이상 step이 인스턴스별로 2.07 / 0.57 / 2.76 / 3.19 %였고, 그 step들이 그 구간 시간의 13.4 / 3.4 / 15.6 / 19.7 %를 차지했다. 인스턴스 1이 가장 작은 것은 궤적 예측 오차가 그 인스턴스에서 가장 작았던 것(3 %)과 같은 순서다.
- v0.62도 같은 대기 prefill 수치를 쓰므로 같은 맹점이 있을 수 있다(영향 크기 미확인).

- 2026-12-08 v0.7-alpha에서 수정(`4ed328e`, report 모드에서 첫 토큰 보고가 없고 엔진에 들어간 요청마다 마지막 chunk 크기를 running prefill 양의 하한으로 더함, 상한 chunk 두 개). 그 뒤 SIM-10~15의 report 모드 run은 모두 이 수정을 포함한다. 효과 수치는 SIM-10 기록.

## 다음에 할 일
- v0.7-alpha 쪽은 끝남. v0.62에도 같은 맹점이 있는지(영향 크기)는 따로 정할 일로 남는다(실측 v0.62 결과를 다시 볼 때).

## 결정 기록
- 2026-12-08 티켓 생성(Claude, 사용자 지시로 원인을 다시 확인한 뒤).
- 2026-12-12 티켓 정리(사용자 지시 "티켓 정리하고"): v0.7-alpha에서 고쳤으므로 해결로 바꿈(Claude).
