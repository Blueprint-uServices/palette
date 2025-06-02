import pandas as pd

def main():
  fname = "causal_data.csv"
  df = pd.read_csv(fname)

  df.fillna(0, inplace=True)


if __name__ == "__main__":
  main()