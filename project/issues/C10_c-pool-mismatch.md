번호: C10
제목: routing 손실과 판정 D가 서로 다른 KV pool로 나눔
종류: 우려
상태: 작업중
상위: D3
관련: D3
근거: project/versions/fluidserve-v0.7-alpha-review-20261207.md (지적 29 / D-8)
관련 페이지: -
갱신: 2026-12-09

## 배경
v0.7-alpha 1차 구현의 네 관점 검토에서 나온 우려다(검토 기록의 지적 번호와 결정 항목: 29 / D-8).
손실은 물리 pool, 판정 D는 물리 pool ÷ prefix 공유 비율로 나눈다.

## 지금까지 알게 된 것
- -

- 2026-12-08 SIM-10 진단: 나타남. 판정 D의 pool(물리 ÷ 공유 비율)이 커서 판정 D가 stock보다 느슨해 결정을 거의 바꾸지 않음(단독 거절 1,417 대 41,367). 근거: diagnosis.md.

- 2026-12-09 사용자 지시("정확한 방법으로 해")로 수정(v07-alpha `c73346c`, simhost-v07a-r8): 판정 D를 물리 KV 기대 궤적 대 물리 용량으로 바꿈. 공유 prefix block은 상수로 남고, 요청마다 자기만 쓰는 block(캐시 안 된 prompt + 생성 토큰, block 올림)이 자라며 끝날 확률만큼 빠짐. 대기 요청과 q의 prompt block은 prefill chunk가 처리되는 step부터 셈. routing 손실 KV 항도 같은 물리 단위. step 시간은 논리 KV 그대로(attention이 공유 여부와 무관하게 context 전체를 읽음). 시뮬레이터 확인 전.

## 다음에 할 일
- 하나로 통일하고 결정 변화를 확인한다.

## 결정 기록
- 2026-12-08 티켓 생성(Claude, 사용자 지시: 우려를 적어 두고 시뮬레이터로 하나씩 해결).
