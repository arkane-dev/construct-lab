"""Demo experiment: a user's own code, using the normal mlflow API."""
import argparse
import os

import matplotlib
matplotlib.use('Agg')
import matplotlib.pyplot as plt
import mlflow
import pandas as pd
from sklearn.ensemble import GradientBoostingRegressor
from sklearn.metrics import mean_absolute_error
from sklearn.model_selection import train_test_split

p = argparse.ArgumentParser()
p.add_argument('--n-estimators', type=int, default=100)
p.add_argument('--lr', type=float, default=0.1)
a = p.parse_args()

df = pd.read_csv('data/housing.csv')
X, y = df.drop(columns='target'), df['target']
Xtr, Xte, ytr, yte = train_test_split(X, y, test_size=0.2, random_state=0)

# The runner has already started a run and set MLFLOW_RUN_ID, so this attaches to it.
with mlflow.start_run():
    mlflow.log_params(vars(a))
    m = GradientBoostingRegressor(n_estimators=a.n_estimators, learning_rate=a.lr, random_state=0)
    m.fit(Xtr, ytr)
    curve = [mean_absolute_error(yte, p) for p in m.staged_predict(Xte)]
    for i, v in enumerate(curve):
        mlflow.log_metric('val_mae', v, step=i)
    mlflow.log_metric('final_mae', curve[-1])
    os.makedirs('outputs', exist_ok=True)
    plt.figure(figsize=(4, 2.5)); plt.plot(curve); plt.xlabel('trees'); plt.ylabel('validation MAE')
    plt.tight_layout(); plt.savefig('outputs/mae.png', dpi=150)
    print(f'final MAE {curve[-1]:.4f}')
