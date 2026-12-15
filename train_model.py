#!/usr/bin/env python3
"""Train a classifier on the dataset exported by the bot.

The labels are the checker's own heuristic verdicts, so the model reproduces
those rules from a few features. It is not independent evidence of blocking.
"""
import argparse
import sys

import pandas as pd
from sklearn.ensemble import RandomForestClassifier
from sklearn.metrics import classification_report
from sklearn.model_selection import train_test_split

FEATURES = ["total_ms", "jitter_ms", "loss_pct", "asn"]
LABEL = "label_block_type"


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("dataset", nargs="?", default="reports/ml_dataset.csv")
    args = parser.parse_args()

    try:
        df = pd.read_csv(args.dataset)
    except (FileNotFoundError, pd.errors.EmptyDataError):
        print(f"No dataset at {args.dataset}: run a check with a database configured", file=sys.stderr)
        return 1

    df = df.dropna(subset=FEATURES + [LABEL])
    counts = df[LABEL].value_counts()
    df = df[df[LABEL].isin(counts[counts >= 2].index)]
    if len(df) < 20 or df[LABEL].nunique() < 2:
        print(f"Not enough data: need 20 rows and 2 classes, got {counts.to_dict()}", file=sys.stderr)
        return 1

    x_train, x_test, y_train, y_test = train_test_split(
        df[FEATURES], df[LABEL], test_size=0.25, random_state=42, stratify=df[LABEL]
    )
    model = RandomForestClassifier(n_estimators=100, random_state=42)
    model.fit(x_train, y_train)
    print(classification_report(y_test, model.predict(x_test), zero_division=0))
    for name, importance in zip(FEATURES, model.feature_importances_):
        print(f"{name}: {importance:.4f}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
