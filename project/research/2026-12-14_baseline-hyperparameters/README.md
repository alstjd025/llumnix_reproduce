# 2026-12-14 비교 시스템의 하이퍼파라미터와 SLO 지원 조사

사용자 요청(2026-12-14): llm-d, PolyServe, vLLM router, Llumnix, SGLang router, NVIDIA Dynamo, LMetric 안의 하이퍼파라미터를 조사하고 분류하고, SLO 지원(없음·단일·이종)과 routing에서 SLO별로 인스턴스를 나누는지 또는 점수를 다르게 주는지를 찾는다.

- `survey.html` — 여덟 시스템과 FluidServe v0.7-alpha-6 비교 페이지. 2026-12-14 보기: 서버에서 127.0.0.1:8091로 띄우고 ssh -L로 연다(아티팩트 게시가 꺼진 세션).
- `reports/` — 조사 에이전트 다섯이 소스 코드(각 보고서 머리에 적은 커밋)에서 file:line으로 확인한 원문 보고서. 영어.
  - `llm-d.md` (llm-d-inference-scheduler c0cc808, GIE f627468)
  - `vllm-router.md` (vllm-project/router 6c23542, production-stack 405a2fa)
  - `sglang-router.md` (sglang 1953fac의 sgl-router, 그리고 이 저장소가 쓰는 lib/sglang 820e97d의 sgl-model-gateway)
  - `dynamo.md` (ai-dynamo/dynamo 469cf92)
  - `lightllm.md` (ModelTC/lightllm c3c694a, Past-Future 브랜치 f50e841, ASPLOS '25 논문; FluidServe와 주장별 대조)
  - `fluidserve-v0.7-alpha-6.md` (v07-alpha 1c622b1, 실측 arm fsxv07af: 결정 경로에서 실제로 읽는 파라미터와 읽지 않는 옛 플래그)
  - `llumnix-polyserve-lmetric.md` (upstream Llumnix aa9097c, PolyServe 논문과 이 저장소의 이식판, LMetric 논문과 blitz-router a005ceb)
- 원본 clone은 `/home/nxclab/scratch/survey-20261214/src/`와 `/home/nxclab/scratch/survey_src/blitz-router`에 있다.
