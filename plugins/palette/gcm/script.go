package gcm

import (
	"log"
	"os"
	"os/exec"
	"path/filepath"
)

func FitGCM(topo_file string, csv_data_file string, output_file string, causal_mechanism string) error {
	path, err := os.Getwd()
	if err != nil {
		return err
	}

	tfp := filepath.Join(path, topo_file)
	csv_df_p := filepath.Join(path, csv_data_file)
	ofp := filepath.Join(path, output_file)
	script_p := filepath.Join(path, "../../../scripts/fit_gcm.py")

	cmd := exec.Command("python", script_p, "--topology", tfp, "--causal_data", csv_df_p, "--out", ofp, "--mechanism", causal_mechanism)
	log.Println(cmd.String())

	out, err := cmd.CombinedOutput()
	if err != nil {
		log.Println(string(out))
		return err
	}

	return nil
}
