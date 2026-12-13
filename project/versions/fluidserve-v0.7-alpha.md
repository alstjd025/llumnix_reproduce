# FluidServe v0.7-alpha — 궤적 판정과 capacity 손실 최소 routing (개발 중)

**이름**: v0.7-alpha (사용자 결정, 2026-12-07). 설계 명세는 연구 티켓 D3(`project/issues/D3_d-trajectory-judgment.md`)이고, 이 문서는 구현과 바이너리를 적는다.
**앞 버전**: v0.62
**상태(2026-12-14)**: 개발 중, 채택 결정 전. 지금 단계는 **v0.7-alpha-6**. 시뮬레이터(SIM-10~17)와 실측(EXP-181·182)에서 시험했다. 해설: https://claude.ai/artifact/QKbp1KoaDAinVFWQFYdqsX (`project/guide/fluidserve-v0.7-alpha-guide.html`).
**이름 규칙(2026-12-14 사용자 결정)**: 버전을 올리지 않고 실험·수정으로 구현이 바뀐 단계를 `v0.7-alpha-1`, `-2`, …로 부른다. 실험 번호나 run 태그로 구현 상태를 부르지 않는다. 판정은 하는 일로 부른다(아래 판정 이름 표).

## 단계

| 단계 | 날짜 | 무엇이 바뀌었나 | 커밋 (Llumnix 브랜치 `v07-alpha`) | 시뮬레이터 정책 host / 실측 바이너리 | 시험한 실험 |
|---|---|---|---|---|---|
| v0.7-alpha-1 | 2026-12-07 | 첫 구현: 궤적(출력 길이 생존 확률 가중, 미래 도착 없음), prefill 지연 판정 + 평균 step 판정(이 둘이 이 단계의 토큰 간격 판정), 첫 토큰 판정, 메모리 예측 판정(논리 KV ÷ 공유 비율), 지금 쥔 양 판정, capacity 손실 routing, 진행 정보는 엔진 step 번호로 추정. 다관점 검토 수정 | `f1bfed9`, `094ecaf`, `a394cf2`, `0cad66a`, `4dcfbcc` | `simhost-v07a-r1` `fb57025c`, `-r2` `2a95ee20` | 단위 테스트만(시뮬레이터 run 없음) |
| v0.7-alpha-2 | 2026-12-08 | 마감 규칙 ②a(도착 기준 누적 마감)를 기본으로, 늦은 요청을 평균 step 판정에 남김(사용자 결정); 게이트웨이 진행 보고(report 모드); 보고 없는 요청 = 첫 토큰 전; 엔진 상태가 숨기는 마지막 prompt chunk 보정(B7) | `e886603`, `ef859da`, `0429281`, `15d7c96`, `4ed328e` | B7 수정 전 `simhost-v07a-r6`(`15d7c96`까지), B7 수정 뒤 `-r7` `3f163a8f` | SIM-10(그림자 run과 첫 결정 run은 B7 수정 전, 이후는 수정 뒤) |
| v0.7-alpha-3 | 2026-12-09 | 메모리 예측 판정과 routing 손실의 KV를 물리 KV로 통일(C10), 대기 요청 prompt KV는 그 prefill이 시작하는 step부터. 비교용으로 토큰 간격 판정을 요청마다 하나로 합친 변형(`--fluidserve-traj-slack merged / merged-cap`) | `c73346c`, `995ca38` | `-r8` `cf81215f`, `-r9` `472be524` | SIM-11 |
| v0.7-alpha-4 | 2026-12-10 | step 시간을 지금 구성 + q로 고정하는 옵션(`--fluidserve-traj-pace now`); 지금 쌓인 여유만 쓰는 토큰 간격 판정(slack-now, `--fluidserve-traj-slack slack-now`); 결정 trace | `5c0c75c`, `502b0f1` | `-r10` `6624564a`, `-r11` `e70cb1e9` | SIM-12, SIM-13, SIM-14 |
| v0.7-alpha-5 | 2026-12-11 | 완료 통지가 온 요청이 다음 엔진 상태까지 "시작하지 않은 요청"으로 읽히던 결함 수정(B8) | `41665e7` | `-r12` `31fe678c`; 실측 스케줄러 `scheduler-v07a-41665e7` `611ba2d1`, 게이트웨이 `gateway-v07a-41665e7` `3b906d25` | SIM-15, SIM-16, EXP-181 |
| v0.7-alpha-6 | 2026-12-13 | 결정 비용 수정(C13): 후보 판정을 q 없는 궤적 + q의 몫으로(결정 비트 단위 같음, `--fluidserve-traj-fast on`), q 없는 궤적을 그 인스턴스의 엔진 상태가 올 때만 다시 계산(`--fluidserve-traj-base-refresh status`) | `37522a5`, `d7f3caf`, `1c622b1` | `-r13` `2790c1ed`, `-r14` `49dcbf4d`; 실측 스케줄러 `scheduler-v07a-r14` `71705aea`, 게이트웨이 `3b906d25` | SIM-17, EXP-182 |

지금 비교 구성(v0.7-alpha-6): `--fluidserve-trajectory=true --fluidserve-traj-slack slack-now --fluidserve-traj-pace now --fluidserve-traj-deadline arrival --fluidserve-traj-routing loss --fluidserve-progress-source report --fluidserve-traj-fast on --fluidserve-traj-base-refresh status`, 게이트웨이 `--notify-progress`. 실측 arm `fsxv07af`. 코드 기본값은 여전히 v0.7-alpha-1·2의 구성이라 인자로 켠다.

## 판정 이름 (2026-12-14부터)

| 하는 일 | v0.62 | v0.7-alpha-1·2 | v0.7-alpha-3 비교 변형 | v0.7-alpha-4 이후 비교 구성 |
|---|---|---|---|---|
| 토큰 간격 판정: 이미 받은 요청들이 계속 마감을 지키는가 | 판정 1(판정선) + 판정 2(처리 중 요청 보호) | prefill 지연 판정(prefill 지연 ≤ 쌓인 여유) + 평균 step 판정(자기 수명 평균 decode step ≤ 명목 TBT) | 합친 판정(남은 수명 동안의 시간 ≤ 남은 마감) | 지금 여유만 쓰는 판정(slack-now) |
| 첫 토큰 판정 | 판정 3 | 첫 토큰 판정 | 같음 | 같음 |
| 메모리 예측 판정 | 판정 4의 일부 | 기대 KV 최댓값 ≤ pool | 물리 KV | 물리 KV |
| 지금 쥔 양 판정 | 판정 4 | 유지 | 유지 | 유지 |
| 사용량 문턱 판정 | 판정 5 | 없음 | 없음 | 없음 |

이전 기록(SIM-10~17, EXP-181·182, 검토 기록, 코드 변수 이름 `failA`~`failD`, `failM`, `failN`)에는 글자 이름(판정 A~D, M, N)이 남아 있다. 대응: A = prefill 지연 판정, B = 평균 step 판정, C = 첫 토큰 판정, D = 메모리 예측 판정, M = 합친 판정, N = 지금 여유만 쓰는 판정(slack-now).

## 계산 격자 (중요 우려 C23)

궤적은 결정 시점부터 앞 256 step은 한 step씩, 그 뒤는 16 step을 한 칸으로 묶어 계산한다(`trajFineSteps`, `trajGridSteps`, v0.7-alpha-1부터). 이 값은 구현 때 Claude가 정했고 사용자 확인을 받지 않았으며, 실제 run에서 결과에 영향이 없는지 확인하지 않았다. 확인 계획은 C23.

## 무엇이 바뀌나 (요약, 자세한 것은 D3)

- 새 판정 경로를 `--fluidserve-trajectory`로 켠다. 끄면 v0.62와 같은 결정이어야 한다(시뮬레이터 정책 출력 md5로 확인).
- 켜면(v0.7-alpha-1·2의 구성): 받아들인 요청들의 기대 궤적(출력 길이 생존 확률 가중, 미래 도착 없음)으로 토큰 간격 판정(prefill 지연 판정: prefill이 끼어드는 지연 ≤ 쌓인 여유, 평균 step 판정: 요청마다 자기 수명 동안 평균 decode step ≤ 명목 TBT), 첫 토큰 판정, 메모리 예측 판정(궤적 KV 최댓값), 지금 쥔 양 판정을 보고, routing은 capacity 손실(인스턴스·ms) 최소. h, 판정 5, 정렬의 사용량 기준은 쓰지 않는다. 지금 비교 구성은 아래 단계 표의 v0.7-alpha-6.
- 비교용 플래그(v0.7-alpha-1 기준; 뒤 단계의 플래그는 단계 표): 여유 사용 모드(prefill / all / none), 마감 기준(first / arrival), routing(손실 / v0.62 정렬), 새 판정을 계산·기록만 하고 결정은 v0.62로 하는 모드(`--fluidserve-traj-shadow`).

## 코드와 바이너리

| 항목 | 값 |
|---|---|
| 브랜치 / worktree | `v07-alpha` (기반 `simhost-v062` `a32c2b5` = v0.62 정책 + `cmd/simhost`) / `/home/nxclab/tools/wt-v07a` |
| 시뮬레이터용 정책 host | `/home/nxclab/tools/staging/simhost-v07a-r2` md5 `2a95ee20180b53b8e3ca486b6f7e7b3f` (커밋 `4dcfbcc`, 검토 수정 반영). 1차 구현 `simhost-v07a-r1` md5 `fb57025c1ce7d52eea1c0f5f1e6c2ff6` (`0cad66a`) |
| 지금 바이너리 | 정책 host `simhost-v07a-r8` md5 `cf81215f4e75dc57f02ca745d7e8a0a4` (`c73346c`: 판정 D와 routing 손실 KV 항을 물리 KV로, 대기 요청 prompt KV를 prefill step부터). BLIS `blis-v07a-progress-r2` md5 `6fe372b9279bca44661ed1534cd53320` |
| 커밋 | `f1bfed9` 플래그, `094ecaf` 구현, `a394cf2` 단위 시험, `0cad66a` simhost arm, `4dcfbcc` 검토 수정, `e886603` 사용자 결정 반영, `ef859da`·`0429281` 진행 정보 보고(C4), `15d7c96` 보고 없는 요청 = 첫 토큰 전, `4ed328e` 숨은 마지막 chunk(B7), `c73346c` 물리 KV 판정 D(C10) |
| 검토 기록 | [fluidserve-v0.7-alpha-review-20261207.md](fluidserve-v0.7-alpha-review-20261207.md): 지적 30건(4개 관점), 확인 27·결정 필요 3·반박 0, 상태 불일치 17곳, 사용자 결정 D-1~D-13 |
| 실측 스케줄러 바이너리 | 위 단계 표 |

## 측정

시뮬레이터 SIM-10~17, 실측 EXP-181·182. 수치는 각 실험 기록과 해설 페이지 17·21절. 논문에 쓸 수치는 채택 뒤 `evidence.md`로 옮긴다.
