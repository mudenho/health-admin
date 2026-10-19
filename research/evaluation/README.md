# Evaluation

Week 5 classification results are persisted in MySQL and exposed through the Research UI/API.

Primary metrics:

- Accuracy
- Macro precision
- Macro recall
- Macro F1
- Per-class precision/recall/F1/support
- Confusion matrix

Use macro F1 as the principal comparative metric when classes are not perfectly balanced.

The test split is reserved for final model evaluation. Routine Week 5 development should run against VALIDATION.
