import sys
import os
import pandas as pd
import numpy as np
import matplotlib.pyplot as plt

def plot_e2e_cdf(directory_path, save_path):
    # Loop through all CSV files in the directory
    line_styles = ['-', '--', '-.', ':']

    plot_order = ["original", "sequential", "concurrent", "pfa", "gcm"]
    all_files = [f for f in os.listdir(directory_path) if f.endswith(".csv")]

    for idx, label in enumerate(plot_order):
        filename = next((f for f in all_files if label in f), None)
        if filename is None:
            print(f"Warning: No file found for label '{label}'")
            continue
        file_path = os.path.join(directory_path, filename)
        df = pd.read_csv(file_path)

        # Convert duration to milliseconds
        df["Duration"] = df["Duration"] / 1e6
        durations = np.sort(df["Duration"])
        n = len(durations)
        y = np.arange(n) / float(n)

        # Plot CDF line
        label = os.path.splitext(filename)[0].split("_")[1]
        linestyle = line_styles[idx % len(line_styles)]
        plt.plot(durations, y, label=label, linestyle=linestyle)

    plt.xlabel('Latency (ms)', fontsize=20)
    plt.ylabel('CDF', fontsize=20)
    plt.legend()
    plt.grid(True)
    plt.tight_layout()
    plt.savefig(save_path, bbox_inches='tight')
    print(f"Saved CDF plot to: {save_path}")


def main():
    if len(sys.argv) != 3:
        print("Usage: python generate_e2e_cdf.py <path/to/stats/dir> <path/to/save>")
        sys.exit(1)

    stats_dir = sys.argv[1]
    save_path = sys.argv[2]

    plot_e2e_cdf(stats_dir, save_path)


if __name__ == '__main__':
    main()
