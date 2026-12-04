package cli

import (
	"bufio"
	"fmt"
	"io"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
)

type prompter struct {
	reader *bufio.Reader
	out    io.Writer
}

func newPrompter(in io.Reader, out io.Writer) *prompter {
	return &prompter{
		reader: bufio.NewReader(in),
		out:    out,
	}
}

func (p *prompter) askString(label, defaultVal string) (string, error) {
	if defaultVal != "" {
		fmt.Fprintf(p.out, "%s [%s]:\n> ", label, defaultVal)
	} else {
		fmt.Fprintf(p.out, "%s:\n> ", label)
	}
	line, err := p.reader.ReadString('\n')
	if err != nil && len(line) == 0 {
		return "", err
	}
	val := strings.TrimSpace(line)
	if val == "" {
		return defaultVal, nil
	}
	return val, nil
}

func (p *prompter) askRequiredString(label string) (string, error) {
	for {
		val, err := p.askString(label, "")
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(val) != "" {
			return val, nil
		}
		fmt.Fprintln(p.out, "Value is required. Please try again.")
	}
}

func (p *prompter) askInt(label string, defaultVal, minVal, maxVal int) (int, error) {
	for {
		raw, err := p.askString(label, strconv.Itoa(defaultVal))
		if err != nil {
			return 0, err
		}
		n, convErr := strconv.Atoi(strings.TrimSpace(raw))
		if convErr != nil || n < minVal || n > maxVal {
			fmt.Fprintf(p.out, "Please enter an integer between %d and %d.\n", minVal, maxVal)
			continue
		}
		return n, nil
	}
}

func (p *prompter) askFloat(label string, minVal, maxVal float64) (float64, error) {
	for {
		raw, err := p.askString(label, "")
		if err != nil {
			return 0, err
		}
		f, convErr := strconv.ParseFloat(strings.TrimSpace(raw), 64)
		if convErr != nil || f < minVal || f > maxVal {
			fmt.Fprintf(p.out, "Please enter a number between %.4f and %.4f.\n", minVal, maxVal)
			continue
		}
		return f, nil
	}
}

func (p *prompter) askYesNo(label string, defaultYes bool) (bool, error) {
	suffix := "[Y/n]"
	if !defaultYes {
		suffix = "[y/N]"
	}
	fmt.Fprintf(p.out, "%s %s ", label, suffix)
	line, err := p.reader.ReadString('\n')
	if err != nil && len(line) == 0 {
		return defaultYes, err
	}
	ans := strings.ToLower(strings.TrimSpace(line))
	if ans == "" {
		return defaultYes, nil
	}
	return ans == "y" || ans == "yes", nil
}

func openInBrowser(target string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("cmd", "/c", "start", "", target)
	case "darwin":
		cmd = exec.Command("open", target)
	default:
		cmd = exec.Command("xdg-open", target)
	}
	return cmd.Start()
}
