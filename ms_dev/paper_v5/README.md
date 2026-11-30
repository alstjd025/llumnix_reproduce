# FluidServe 원고 5판 (2026-11-30)

리비전(ATC '27 목표) 서사를 다시 짠 5판이다. 중심 주장: "cluster admission에서 예측은 feasibility가 아니라 selection에 속한다."
게시본: https://claude.ai/artifact/SQc1b4YFPEghHKqKZfvQBw (아래 `fluidserve_paper_v5.html`과 같은 내용).
원래 작업 위치는 `/home/nxclab/scratch/pitch/`(git 아님)이고, 이 디렉토리는 2026-11-30에 그곳에서 복사한 사본이다. 원본은 지우지 않았다.

| 경로 | 내용 |
|---|---|
| `fluidserve_paper_v5.html` | 게시한 완성본. 스타일과 그림(inline SVG)이 다 들어 있어 브라우저에서 바로 열린다 |
| `source/v5_final.html` | 완성본의 본문 원본(그림 자리는 `{{이름}}`). F 점검 반영 후 |
| `source/v5_final.pre_F.html`, `v5_draft1.html`, `v5_draft2.html` | F 점검 직전본, 1차·2차 초안 |
| `source/v5_p*.html`, `d2_p*.html`, `x2/` | 초안을 부분별로 쓴 조각(1차, 2차, X2 응답으로 고친 조각) |
| `source/v4_full.html`, `v4_body.html` | 4판. 5판은 4판의 stylesheet를 그대로 쓴다 |
| `notes/A1_scale_risks.md` | 인스턴스 수가 늘 때의 위험 6개(검증 결과는 SIM-06 기록과 `project/revision.md` R35~R38; 5·6번 메커니즘은 틀린 것으로 확인됨) |
| `notes/A2_related_recheck.md`, `A3_critique.md` | 관련 연구 재확인, 4판 비판 |
| `notes/B1_design.md`, `B2_design.md`, `C_blueprint.md` | 구성안 둘과 최종 골격 |
| `notes/R1~R3_review1.md`, `X1_response.md`, `X2_response.md` | 1차 초안에 대한 리뷰 셋과 응답 |
| `notes/Y1_audit.md`, `Y2_review.md`, `F_check.md` | 2차 초안 감사, 처음 보는 리뷰어의 리뷰(2/5), 사용자 피드백 F1~F11 반영 점검 |
| `figures/charts*.py`, `charts_all.json`, `build_v5.py` | 그림 생성과 조립. 순서 charts.py → charts2 → … → charts6 → build_v5. 스크립트 안의 경로는 원래 위치(`/home/nxclab/scratch/pitch/`) 기준이다 |
| `verify/` | 2026-11-30 규모 위험 검증에 쓴 분석 스크립트와 출력 |

남은 것(2026-11-30 기준): 그림 5(a)(b)는 아직 자리만 있다(기존 로그로 계산 가능, GPU 불필요). 사용자 피드백 대기 중.
