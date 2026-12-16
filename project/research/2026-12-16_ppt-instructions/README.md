# 2026-12-17 TNXC 발표 덱 작성 지시 (PowerPoint 안의 Claude에게 넘기는 용도)

원본 덱: 20261217_TNXC_MinsungKim.pptx(사용자 업로드, 수정하지 않음). 세 에이전트 검토를 합친 것.
원문 검토: 이 디렉토리의 대화 기록과 /home/nxclab/scratch/ppt1217/v2/BRIEF.md.

## 0. 공통 규칙 (모든 쪽)

- 슬라이드 글은 영어, 발표자 노트는 한국어. "AR algorithms"는 "AR policies"로, "A/R"·"AR"은 처음에 "admission and routing (AR)"로 풀고 이후 AR.
- 정책 이름: vLLM router, Llumnix SLO (리비전 수정판), PolyServe, llm-d, FluidServe. 그림 범례의 "vLLM"은 "vLLM router", "Llumnix"는 "Llumnix SLO"로. 논문 Fig 13을 쓸 때만 "Llumnix SLO (paper version)".
- 숫자마다 출처 각주를 작게: run 수, 시뮬레이터 여부. 반드시 붙일 각주 세 개:
  1. "Llumnix SLO on 8B: simulator (BLIS), 1 run" (8B 그림 전부. 그림 파일에 (sim) 표시가 없음)
  2. "FluidServe results: earlier versions (v0.62 on 70B, v0.61 on 8B); the design shown is v0.7-alpha"
  3. "Baselines measured in different sessions; 2 runs each unless noted"
- SLO 판정 규칙(ladder95): token i의 마감 = 도착 + TTFT budget + i × TBT budget, 요청은 token의 95 % 이상이 마감 안이면 성공.
- 쓰지 않을 말: "zero-tuning", "parameter-free", "strawman"(뜻이 다름), "algorithm"을 주어로.
- 색 규칙(덱 전체 통일): 빨강 = over-admit, 파랑 = over-reject, 보라 = 둘 다, 초록 = 이상점/FluidServe.
- 그림 파일 위치: /home/nxclab/llumnix_reproduce/ms_dev/ppt_figures_20261216/ (값 CSV는 Agent_applications/agent_motivation_experiment/paper_figures/ 같은 이름).

(이하 내용은 같은 날 사용자에게 보낸 답과 같다.)
