import os
import glob
import subprocess
import sys

def main():
    fixtures = sorted(glob.glob("fixtures/*.json"))
    if not fixtures:
        print("No fixtures found in fixtures/ directory.")
        return

    # Use the same python interpreter we are running under
    python_bin = sys.executable

    print(f"Found {len(fixtures)} fixtures. Running batch replay...")
    for idx, f in enumerate(fixtures):
        print(f"\n==================================================")
        print(f" RUNNING SCENARIO {idx+1}/{len(fixtures)}: {os.path.basename(f)}")
        print(f"==================================================")
        cmd = [python_bin, "scripts/replay_cli.py", "--fixture", f, "--case-replay"]
        result = subprocess.run(cmd, capture_output=False)
        if result.returncode != 0:
            print(f"Scenario failed with exit code: {result.returncode}")
        else:
            print(f"Scenario finished successfully.")

if __name__ == "__main__":
    main()
