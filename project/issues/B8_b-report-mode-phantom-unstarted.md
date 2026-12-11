번호: B8
제목: report 모드에서 이미 decode 중인 요청이 "아직 시작하지 않은 대기 요청"으로 읽혀 인스턴스를 막음
종류: 결함
상태: 열림
상위: D3
관련: C4, X2, C19, D3
근거: Agent_applications/agent_motivation_experiment/experiments/SIM-14_v07a-slack-now-other-conditions.md(결과 뒤 분석); SIM-13 trace(`/NHNHOME/nxclab_simreplay/sim13_trace/trace_sim13s.jsonl`)와 정책 기록 대조; 스크립트 scratchpad/q1/phantom.py
관련 페이지: -
갱신: 2026-12-11

## 배경
slack-now가 의도대로 동작하는지 사용자가 물어서(2026-12-11), 판정 N의 거절을 정한 요청을 시뮬레이션의 실제 토큰 시각과 대조했다.

## 지금까지 알게 된 것
- 70B 섞인 trace(SIM-13 slack-now run)에서 판정 N 거절의 약 4분의 1은 "아직 시작하지 않았고 첫 decode 시점에 이미 늦을 대기 요청"이 정했다. 그 거절의 99.9 %에서 그 요청은 실제로는 결정 시점보다 앞서 첫 토큰을 냈다(실제 첫 토큰 뒤 경과 시간 중앙값 약 17초). 그런 요청이 서로 다른 요청으로 9,615건(routing된 요청의 약 12 %)이다. 수치는 SIM-14 파일.
- 정책 쪽에서 이 요청들은 진행 보고 기록이 없는 경로(`fluidserve_progress.go` trajProgressOf의 첫 토큰 보고 없음 분기)로 읽힌다: j = 0, 여유 = 도착 + TTFT − 지금. 그래서 시간이 갈수록 여유가 음수로 커지고, 필요 속도가 빈 인스턴스 step 아래로 내려가 제외될 때까지(chat이면 도착 뒤 약 19초) 그 인스턴스의 모든 새 요청을 막는다.
- 첫 토큰 보고 자체는 거의 모든 요청에 대해 도착했다(정책 지표의 첫 토큰 표본 83,883건). 그래서 기록이 나중에 사라지거나 다른 이유로 읽히지 않는 것으로 보인다. 확인한 것: 요청 번호 중복 없음, 기록 최대 나이 20분이라 만료 아님. 원인은 아직 모른다.
- 정책 지표 `scheduler_fluidserve_traj_progress_unstarted_total{estimate=decoding}`가 291,304(궤적 구성의 요청 단위)로 같은 현상을 가리킨다.

## 다음에 할 일
- simhost에 진단 기록(요청별 보고 수신·삭제·완료 처리 시각)을 넣어 70B 섞인 trace를 다시 돌리고, 기록이 언제 왜 없어지는지 찾는다.
- 고친 뒤 SIM-13·14의 slack-now 결과를 다시 낸다(지금 결과는 이 결함이 거절을 늘린 상태의 값).

## 결정 기록
- 2026-12-11 티켓 생성(Claude, 사용자 질문에 답하며 SIM-13 trace를 실제 토큰 시각과 대조하다가 찾음).
