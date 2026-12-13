번호: C14
제목: 실측 arm 검증 스크립트에 v0.7-alpha 플래그가 없음
종류: 우려
상태: 해결
상위: D3
관련: D3
근거: project/versions/fluidserve-v0.7-alpha-review-20261207.md (지적 11 / D-12)
관련 페이지: -
갱신: 2026-12-13

## 배경
v0.7-alpha 1차 구현의 네 관점 검토에서 나온 우려다(검토 기록의 지적 번호와 결정 항목: 11 / D-12).
`ms_dev/scripts/set_scheduler_profiling.py`가 새 플래그를 확인하지 않는다.

## 지금까지 알게 된 것
- 지금은 시뮬레이터만 쓰므로 해당 없음.

- 2026-12-12~13: `ms_dev/scripts/set_scheduler_profiling.py`에 `FS_TRAJECTORY`, `FS_TRAJ_SLACK`, `FS_TRAJ_DEADLINE`, `FS_TRAJ_ROUTING`, `FS_PROGRESS_SOURCE`, `FS_TRAJ_PACE`(커밋 `3e362b9`), `FS_TRAJ_FAST`, `FS_TRAJ_BASE_REFRESH`(`6b5aecd`)와 시작 줄 검사, 게이트웨이 `GW_NOTIFY_PROGRESS` → `--notify-progress`를 넣었다. 드라이버 `run_exp181_hour.sh`는 prep 단계에서 v0.7-alpha 플래그를 지운다. EXP-181·182 실측에서 `verified`로 확인.

## 다음에 할 일
- 없음.

## 결정 기록
- 2026-12-08 티켓 생성(Claude, 사용자 지시: 우려를 적어 두고 시뮬레이터로 하나씩 해결).
- 2026-12-13 실측에서 확인되어 해결로 바꿈(Claude).
