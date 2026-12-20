# FluidServe 버전 목록

2026-11-10부터 구성을 "논문 버전", "대조군" 같은 말 대신 **버전으로 부른다**(사용자 결정). 번호 규칙은 v0.1.1 때 정한 것을 그대로 쓴다:

- **minor(0.x)**: 기본 구성에서 결정 규칙이 바뀌거나, 판정에 들어가는 양의 정의가 바뀐다.
- **patch(0.x.y)**: 정책이 읽는 입력이나 계측만 바뀌거나, 기본값이 꺼진 플래그만 더해져 기본 구성의 결정이 그대로다.
- **후보(-후보N)**: 실험 중이고 아직 채택하지 않은 구성.
- 플래그 하나만 켜 본 변형은 "버전 + 플래그"로 부른다(예: "v0.5 + pace horizon 50").
- 버전마다 명세 문서 하나: 바이너리 md5(파드 안 `md5sum /proc/1/exe`로 확인한 값), 플래그, 앞 버전과 다른 점, 그 버전으로 측정한 실험.
  태그는 문서에 적은 이름이다. git 태그는 push와 함께 사용자가 정한다.

| 버전 | 날짜 | 스케줄러 / 게이트웨이 | arm 이름 | 한 줄 | 명세 |
|---|---|---|---|---|---|
| v0.1 | 2026-07-28 | `57af20bf` | | 첫 명세 | `archive/llumnix_reproduce/ms_dev/notes/fluidserve-v0.1.md` |
| v0.1.1 | 2026-08-02 | `c3c6a351` | | 길이 프로파일 교체(입력) | 같은 곳 `fluidserve-v0.1.1.md` |
| v0.1.2 | 2026-08-08 | `5a572dc2` | | 메커니즘 셋을 꺼진 플래그로 추가 | `fluidserve-v0.1.2.md` |
| v0.2 | 2026-08-08 | `a96dac12` | | prefix 인식 기본 켬 | `fluidserve-v0.2.md` |
| v0.3 | 2026-08-26 | `d867351a` | `fsv3` | 첫 토큰 추정 항 + 기본값 넷 | `fluidserve-v0.3.md` |
| **v0.4** | 2026-08-28 | `6dc9f035` / `0efb664a` | `fsv3capgnofrct75` | 클래스별 인스턴스 상한, 강제 배치 끔, swe 토큰당 75 ms. **NSDI 제출 논문의 구성** | `fluidserve-v0.4.md`, `project/system.md` |
| **v0.5** | 2026-11-05 | `3a1d2354` / `05745270` | `fsexactprog` | 완료 통지로 처리 중 목록 유지 + 엔진 대기 요청 제외 + 통지 누락 수정 | [fluidserve-v0.5.md](fluidserve-v0.5.md) |
| v0.5.1~v0.5.5 | 2026-11-06~10 | `783a574e`·`4585b1f4`·`302638b0`·`359aac2c`·`5f6fa02a` | | v0.5에 기본값이 꺼진 플래그만 더한 바이너리(진단·실험용). 플래그를 안 켜면 v0.5와 같은 결정 | [fluidserve-v0.5.md](fluidserve-v0.5.md) §4 |
| **v0.6-후보1** | 2026-11-10 | `5f6fa02a` + 플래그 / `05745270` | `fsnewh25`·`fsnewh100`·`fsnewh200` | v0.5 + 정점 KV 예측 + 여유 기준 보호 | [fluidserve-v0.6-candidate1.md](fluidserve-v0.6-candidate1.md) |
| v0.5.6 | 2026-11-10 | `f532e712` | | v0.5.5 + `--fluidserve-ladder-gate`(기본 꺼짐) | [fluidserve-v0.5.md](fluidserve-v0.5.md) §4 |
| **v0.6-후보2** | 2026-11-10 | `f532e712` + 플래그 / `05745270` | `fsc2h25`·`fsc2h100`·`fsc2h200` | v0.6-후보1 + ladder 판정선 + KV 한도 0.98 | [fluidserve-v0.6-candidate2.md](fluidserve-v0.6-candidate2.md) |
| v0.5.7 | 2026-11-12 | `cb12ee4e` | `fsshadowv` | v0.5.6 + `--fluidserve-shadow-variants`(기본 꺼짐, 켜도 결정은 v0.5 그대로) | [fluidserve-v0.5.md](fluidserve-v0.5.md) §4 |
| v0.5.8 | 2026-11-14 | `7dc2355c` | | v0.5.7 + `--fluidserve-gate-utilisation`(기본 0.9 = v0.5와 같은 결정) | [fluidserve-v0.5.md](fluidserve-v0.5.md) §4 |
| **v0.6-후보3** | 2026-11-14 | `7dc2355c` + `FS_GATE_UTIL=1.0` / `05745270` | `fsg10` | v0.5 + 판정선 0.9 → 1.0 × 명목 budget (EXP-158 shadow에서 통과한 가장 단순한 변경) | [fluidserve-v0.6-candidate3.md](fluidserve-v0.6-candidate3.md) |
| v0.6-후보4 | 2026-11-16 | `7dc2355c` + `FS_GATE_UTIL=1.0` + `FS_DEADLINE_FEASIBLE=true` / `05745270` | `fsg10dl` | → **v0.6으로 채택** | [fluidserve-v0.6-candidate4.md](fluidserve-v0.6-candidate4.md) |
| **v0.6** | 2026-11-17 | `7dc2355c` + `FS_GATE_UTIL=1.0` + `FS_DEADLINE_FEASIBLE=true` / `05745270` | `fsg10dl` | v0.5 + 토큰당 시간 판정선 0.9 → 1.0 × budget + 첫 토큰 마감을 가능/불가 판정에 넣음. **지금 기준선** | [fluidserve-v0.6.md](fluidserve-v0.6.md) |
| **v0.61** | 2026-11-24 | `1de94045` + `FS_INSTANCE_CAP=false` + `FS_KV_PRICE=dual` / `3590c1af` | `fsxdual` | v0.6 + 물리 KV stock 메모리 판정 + 사용량 문턱 판정(KV·GPU 시간, 받지 못한 수요로 움직임) + cap 끔. EXP-177의 D3. 검증 중이라 v0.7이 아니라 v0.61(사용자 결정) | [fluidserve-v0.61.md](fluidserve-v0.61.md) |
| **v0.62** | 2026-11-29 | `7617e00d` + `FS_INSTANCE_CAP=false` + `FS_KV_PRICE=dual` / `3590c1af` | `fsxdual62` | v0.61 + decode 중인 요청이 없는 인스턴스에서 사용량 문턱을 0으로(빈 인스턴스가 잠기던 버그 수정, EXP-180). **지금 기준 버전**(사용자 결정) | [fluidserve-v0.62.md](fluidserve-v0.62.md) |
| v0.7-alpha | 2026-12-07 | 개발 중, 지금 단계 v0.7-alpha-6(2026-12-13); 시뮬레이터 SIM-10~17, 실측 EXP-181·182 | | 궤적 판정 + capacity 손실 최소 routing, h·판정 5 없음. 단계 -1~-6과 판정 이름은 버전 문서. 설계 D3 | [fluidserve-v0.7-alpha.md](fluidserve-v0.7-alpha.md) |
| **v0.10** | 2026-12-21~ | FluidServe 저장소 (독립 proxy, stock vLLM 0.34) | | Llumnix에서 분리한 독립 admission·routing proxy. 결정 로직은 v0.7-alpha-6에서 출발, 단계 v0.10-alpha-1(이식, 결정이 v0.7-alpha-6과 같음)·-2(관찰 방식 엔진 상태). 개발 중 | [fluidserve-v0.10.md](fluidserve-v0.10.md) |

**같은 버전 안의 단계(2026-12-14 사용자 결정)**: 버전을 올리지 않고 실험·수정으로 구현이 바뀌면 `v0.7-alpha-1`, `-2`, …처럼 번호를 붙여 부르고, 단계와 커밋의 대응은 그 버전 문서에 적는다.
