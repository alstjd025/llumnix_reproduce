번호: C4
제목: 진행 토큰 수와 첫 토큰 시각을 엔진 step 번호로 추정한다
종류: 우려
상태: 작업중
상위: D3
관련: D3
근거: project/versions/fluidserve-v0.7-alpha-review-20261207.md (지적 2, 13, 28 일부 / D-2)
관련 페이지: -
갱신: 2026-12-08

## 배경
v0.7-alpha 1차 구현의 네 관점 검토에서 나온 우려다(검토 기록의 지적 번호와 결정 항목: 2, 13, 28 일부 / D-2).
스케줄러는 요청별 토큰 수를 받지 않고 엔진 step 번호에서 추정하며(오래된 step 번호 때문에 10~18토큰까지 많게 셀 수 있음), 첫 토큰 시각은 진행을 처음 본 시각이다(최대 0.5 s 이상 늦음). 여유를 크게 잡아 판정이 허용 쪽으로 틀린다. ②a에서는 첫 토큰 시각 오차는 빠지고 토큰 수 오차만 남는다.

## 지금까지 알게 된 것
- 사용자(2026-12-08): 추정을 또 보정하는 것은 번거롭고 정확하지도 않다, 정확히 하는 방법은 없나. 정확한 방법: gateway는 응답 스트림을 중계하므로 첫 토큰 시각과 누적 토큰 수를 정확히 안다. 같은 종류의 추정 문제를 v0.5에서 gateway의 완료 통지(`/complete`, `--notify-completion`)로 바꿔 해결한 선례가 있고, upstream Llumnix의 lite mode도 gateway가 요청별 토큰 수를 스케줄러에 갱신하는 구조(`pkg/lrs`의 `RequestState.numTokens`, `UpdateRequestState`)를 갖고 있다. 엔진(vLLM)은 수정하지 않는다.

- 2026-12-08 구현: 스케줄러 `/progress`와 `--fluidserve-progress-source estimate|report`(Llumnix `ef859da`·`0429281`), gateway `--notify-progress`(코드만, 배포 안 함), BLIS 진행 사건과 실제 상태 기록(별도 clone `1fdd420c`, 기본 꺼짐), simhost `progress` 메시지. 검토 지적 14건 중 9건 수정, 5건 결정 대기(검토 기록 9절).

## 다음에 할 일
- gateway가 `/progress`(요청 id, 첫 토큰 시각, 누적 토큰 수)를 보고하게 하고, 시뮬레이터에서는 simhost `progress` 메시지와 BLIS 사건(별도 BLIS worktree)으로 같은 정보를 준다. 추정값 대 보고값을 시뮬레이터에서 비교한다. 남는 오차는 보고 주기만큼이고 방향은 보수적(토큰 수를 적게 셈)이다.

## 결정 기록
- 2026-12-08 티켓 생성(Claude, 사용자 지시: 우려를 적어 두고 시뮬레이터로 하나씩 해결).
