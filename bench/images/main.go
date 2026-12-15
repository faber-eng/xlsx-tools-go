package main

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	xlsx "github.com/faber-eng/xlsx-tools-go"
)

const batchSize = 1000

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "plain" || os.Args[1] == "images") {
		if err := runChild(os.Args[1], argument(2, 1000000), argument(3, 10000)); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if err := runParent(argument(1, 1000000), argument(2, 10000)); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func argument(index, fallback int) int {
	if len(os.Args) > index {
		if value, err := strconv.Atoi(os.Args[index]); err == nil {
			return value
		}
	}
	return fallback
}

func chunk(kind string, data []byte) []byte {
	body := append([]byte(kind), data...)
	out := binary.BigEndian.AppendUint32(nil, uint32(len(data)))
	out = append(out, body...)
	return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(body))
}

func noisePNG(width, height int, seed uint32) []byte {
	state := seed*2654435761 + 1
	rowLength := 1 + width*3
	raw := make([]byte, rowLength*height)
	for index := range raw {
		state ^= state << 13
		state ^= state >> 17
		state ^= state << 5
		if index%rowLength != 0 {
			raw[index] = byte(state)
		}
	}
	header := binary.BigEndian.AppendUint32(nil, uint32(width))
	header = binary.BigEndian.AppendUint32(header, uint32(height))
	header = append(header, 8, 2, 0, 0, 0)
	var compressed bytes.Buffer
	writer, _ := zlib.NewWriterLevel(&compressed, zlib.BestSpeed)
	writer.Write(raw)
	writer.Close()
	out := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}
	out = append(out, chunk("IHDR", header)...)
	out = append(out, chunk("IDAT", compressed.Bytes())...)
	return append(out, chunk("IEND", nil)...)
}

func thumbnailFolder() string {
	return filepath.Join(os.TempDir(), "xlsx-tools-go-bench-thumbnails")
}

func runParent(rows, distinct int) error {
	folder := thumbnailFolder()
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return err
	}
	defer os.RemoveAll(folder)
	var slab bytes.Buffer
	lengths := make([]int, distinct)
	for index := range lengths {
		picture := noisePNG(32, 32, uint32(index))
		lengths[index] = len(picture)
		slab.Write(picture)
	}
	if err := os.WriteFile(filepath.Join(folder, "thumbnails.bin"), slab.Bytes(), 0o600); err != nil {
		return err
	}
	encoded, _ := json.Marshal(lengths)
	if err := os.WriteFile(filepath.Join(folder, "lengths.json"), encoded, 0o600); err != nil {
		return err
	}
	for _, mode := range []string{"plain", "images"} {
		output, err := exec.Command(os.Args[0], mode, strconv.Itoa(rows), strconv.Itoa(distinct)).CombinedOutput()
		fmt.Print(string(output))
		if err != nil {
			return err
		}
	}
	return nil
}

func loadThumbnails() ([][]byte, error) {
	slab, err := os.ReadFile(filepath.Join(thumbnailFolder(), "thumbnails.bin"))
	if err != nil {
		return nil, err
	}
	encoded, err := os.ReadFile(filepath.Join(thumbnailFolder(), "lengths.json"))
	if err != nil {
		return nil, err
	}
	var lengths []int
	if err := json.Unmarshal(encoded, &lengths); err != nil {
		return nil, err
	}
	pictures := make([][]byte, len(lengths))
	position := 0
	for index, length := range lengths {
		pictures[index] = slab[position : position+length]
		position += length
	}
	return pictures, nil
}

func runChild(mode string, rows, distinct int) error {
	pictures, err := loadThumbnails()
	if err != nil {
		return err
	}
	output := filepath.Join(os.TempDir(), "xlsx-tools-go-bench-images-"+mode+".xlsx")
	defer os.Remove(output)
	started := time.Now()
	writer, err := xlsx.CreateFile(output, xlsx.Options{MaxImages: 2000000})
	if err != nil {
		return err
	}
	if err := writer.WriteHeader("<tr><th>Id</th><th>Name</th><th>Picture</th></tr>"); err != nil {
		return err
	}
	sources := make([]xlsx.ImageSource, len(pictures))
	for index, picture := range pictures[:distinct] {
		sources[index] = xlsx.ImageBytes(picture)
	}
	batch := make([]xlsx.Row, 0, batchSize)
	for start := 0; start < rows; start += batchSize {
		batch = batch[:0]
		for index := start; index < min(start+batchSize, rows); index++ {
			cell := xlsx.Cell{Value: xlsx.Text("")}
			if mode == "images" {
				cell.Image = xlsx.Image(sources[index%distinct])
			}
			batch = append(batch, xlsx.Row{Cells: []xlsx.Cell{{Value: xlsx.Int(int64(index))}, {Value: xlsx.Text("Item " + strconv.Itoa(index))}, cell}})
		}
		if err := writer.WriteRows(batch); err != nil {
			return err
		}
	}
	result, err := writer.Close()
	if err != nil {
		return err
	}
	info, err := os.Stat(output)
	if err != nil {
		return err
	}
	fmt.Printf("%s: %d rows, %d images, %d skipped, %.2f s, peak memory %.0f MB, output %.1f MB\n", mode, result.Rows, result.Images, result.SkippedImages, time.Since(started).Seconds(), float64(peakMemory())/1e6, float64(info.Size())/1e6)
	return nil
}
