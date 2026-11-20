# Final held-out TEST protocol

After model selection is complete on DEVELOPMENT/VALIDATION, the selected multimodal experiment may open the TEST split
exactly once.

For the current study, EXP-003B (Gemini 3.5 Flash-Lite, `multimodal_zero_shot` v1, prompt
`health-admin-doc-classification-v1`) is the selected method because it achieved 10/10 correct classifications on the
family-held-out VALIDATION split.

## Protocol

1. Preserve the completed VALIDATION predictions and metrics unchanged.
2. Start TEST only through `POST /api/v1/experiments/:id/run-final-test`.
3. The same experiment configuration, provider model ID, prompt, PDF transport, and asynchronous reliability controls
   are reused.
4. TEST predictions and metrics are stored separately in `final_test_classification_results` and `final_test_metrics`.
5. Once `final_test_metrics` exists, another TEST start is rejected. The final result is locked.
6. TEST errors may be operationally retried by the existing multimodal job machinery, but the model/prompt must not be
   tuned in response to TEST outcomes.
7. Report TEST performance as the final held-out estimate for `health-admin-v1`. Do not use TEST failures to create a
   revised v1 model. Any later tuning requires a new dataset/experiment version and a new untouched test set.

## UI

For the selected completed Gemini 3.5 Flash-Lite experiment, Research shows **Run final TEST**. While running, the
existing multimodal progress UI displays `TEST`. After completion, **Final TEST results** becomes available and the run
is locked.
