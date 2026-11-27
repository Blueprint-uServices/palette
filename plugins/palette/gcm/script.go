package gcm

import (
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"

	"github.com/blueprint-uservices/palette/plugins/palette/timing"
)

func FitGCM(topo_file string, csv_data_file string, output_file string, quantilePoints int) error {
	defer timing.Start("fit", "fit_api_models")(map[string]any{"topology": topo_file})
	path, err := os.Getwd()
	if err != nil {
		return err
	}

	tfp := filepath.Join(path, topo_file)
	csv_df_p := filepath.Join(path, csv_data_file)
	ofp := filepath.Join(path, output_file)
	script_p := filepath.Join(path, "../../../scripts/fit_gcm.py")

	cmd := exec.Command("python", script_p, "--topology", tfp, "--causal_data", csv_df_p, "--out", ofp, "--quantile_points", strconv.Itoa(quantilePoints))
	log.Println(cmd.String())

	out, err := cmd.CombinedOutput()
	if err != nil {
		log.Println(string(out))
		return err
	}

	return nil
}

func FitStateModels(topo_file string, state_data_file string, output_file string, quantilePoints int, fitArgs ...string) error {
	defer timing.Start("fit", "fit_state_models")(map[string]any{"topology": topo_file})
	path, err := os.Getwd()
	if err != nil {
		return err
	}

	tfp := filepath.Join(path, topo_file)
	sdp := filepath.Join(path, state_data_file)
	ofp := filepath.Join(path, output_file)
	script_p := filepath.Join(path, "../../../scripts/fit_gcm.py")

	cmd := exec.Command("python", append([]string{"-u", script_p, "--topology", tfp, "--state_data", sdp, "--states_out", ofp, "--quantile_points", strconv.Itoa(quantilePoints)}, fitArgs...)...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	log.Println(cmd.String())

	return cmd.Run()
}
