import pandas as pd
from sklearn.model_selection import train_test_split
from sklearn.ensemble import RandomForestClassifier
from sklearn.metrics import classification_report

# 1. Загрузка данных
df = pd.read_csv('reports/ml_dataset.csv')

# 2. Подготовка признаков (Features)
features = ['total_ms', 'jitter_ms', 'loss_pct', 'asn']
X = df[features]
y = df['label_block_type'] # Целевая переменная (OK, IP_BLOCK, SNI_BLOCK, etc.)

# 3. Разделение на обучающую и тестовую выборки
X_train, X_test, y_train, y_test = train_test_split(X, y, test_size=0.2, random_state=42)

# 4. Обучение модели
clf = RandomForestClassifier(n_estimators=100)
clf.fit(X_train, y_train)

# 5. Оценка качества
y_pred = clf.predict(X_test)
print(classification_report(y_test, y_pred))

# 6. Важность признаков (что больше всего влияет на блокировку?)
importances = clf.feature_importances_
for f, imp in zip(features, importances):
    print(f"{f}: {imp:.4f}")
