# FluidServe v0.7-alpha — 궤적 판정과 capacity 손실 최소 routing (개발 중)

**이름**: v0.7-alpha (사용자 결정, 2026-12-07). 설계 명세는 연구 티켓 D3(`project/issues/D3_d-trajectory-judgment.md`)이고, 이 문서는 구현과 바이너리를 적는다.
**앞 버전**: v0.62
**상태**: 1차 구현과 다관점 검토·수정 완료(2026-12-07). 시뮬레이터 실험 전. 실측에 쓴 적 없음. GPU를 쓰지 않으며 검증은 시뮬레이터(BLIS + simhost)로만 한다(사용자 지시 2026-12-07).

## 무엇이 바뀌나 (요약, 자세한 것은 D3)

- 새 판정 경로를 `--fluidserve-trajectory`로 켠다. 끄면 v0.62와 같은 결정이어야 한다(시뮬레이터 정책 출력 md5로 확인).
- 켜면: 받아들인 요청들의 기대 궤적(출력 길이 생존 확률 가중, 미래 도착 없음)으로 판정 A(prefill 간섭 ≤ 쌓인 여유), B(요청마다 자기 수명 동안 평균 decode step ≤ 명목 TBT), C(첫 토큰), D(궤적 KV 최댓값)를 보고, routing은 capacity 손실(인스턴스·ms) 최소. h, 판정 5, 정렬의 사용량 기준은 쓰지 않는다.
- 비교용 플래그: 여유 사용 모드(prefill / all / none), 마감 기준(first / arrival), routing(손실 / v0.62 정렬), 그림자 모드(새 판정을 계산·기록만 하고 결정은 v0.62).

## 코드와 바이너리

| 항목 | 값 |
|---|---|
| 브랜치 / worktree | `v07-alpha` (기반 `simhost-v062` `a32c2b5` = v0.62 정책 + `cmd/simhost`) / `/home/nxclab/tools/wt-v07a` |
| 시뮬레이터용 정책 host | `/home/nxclab/tools/staging/simhost-v07a-r2` md5 `2a95ee20180b53b8e3ca486b6f7e7b3f` (커밋 `4dcfbcc`, 검토 수정 반영). 1차 구현 `simhost-v07a-r1` md5 `fb57025c1ce7d52eea1c0f5f1e6c2ff6` (`0cad66a`) |
| 지금 바이너리 | 정책 host `simhost-v07a-r5` md5 `ca1acc4e6040de3d9d82f22612f6f82f` (`0429281`: 진행 정보 보고 경로 포함, `--fluidserve-progress-source estimate|report`). BLIS `blis-v07a-progress-r2` md5 `6fe372b9279bca44661ed1534cd53320` (별도 clone `/home/nxclab/tools/blis-v07a` 브랜치 `v07a-progress` `1fdd420c`, 기준 `6c0c603e`; 진행 보고·실제 상태 기록 옵션은 기본 꺼짐) |
| 커밋 | `f1bfed9` 플래그, `094ecaf` 구현, `a394cf2` 단위 시험, `0cad66a` simhost arm, `4dcfbcc` 검토 수정, `e886603` 사용자 결정 반영, `ef859da`·`0429281` 진행 정보 보고(C4) |
| 검토 기록 | [fluidserve-v0.7-alpha-review-20261207.md](fluidserve-v0.7-alpha-review-20261207.md): 지적 30건(4개 관점), 확인 27·결정 필요 3·반박 0, 상태 불일치 17곳, 사용자 결정 D-1~D-13 |
| 실측 스케줄러 바이너리 | 아직 없음 |

## 측정

아직 없음. 시뮬레이터 실험은 SIM-10부터 사전 기록 후 진행한다.
