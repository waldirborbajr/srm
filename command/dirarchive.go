package command

import (
	"archive/tar"
	"compress/zlib"
	"encoding/base64"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const dirArchiveSuffix = ".tar.zlib"

func formatDirArchiveName(parentDir, dirName string) string {
	return "{" + base64.RawURLEncoding.EncodeToString([]byte(parentDir)) + "}" + dirName + dirArchiveSuffix
}

func splitDirArchive(rawName string) (parentDir, dirName string, ok bool) {
	if !strings.HasPrefix(rawName, "{") || !strings.HasSuffix(rawName, dirArchiveSuffix) {
		return "", "", false
	}
	closeIdx := strings.Index(rawName, "}")
	if closeIdx <= 1 {
		return "", "", false
	}
	encodedParent := rawName[1:closeIdx]
	decodedBytes, err := base64.RawURLEncoding.DecodeString(encodedParent)
	if err != nil || len(decodedBytes) == 0 {
		return "", "", false
	}
	name := strings.TrimSuffix(rawName[closeIdx+1:], dirArchiveSuffix)
	if name == "" {
		return "", "", false
	}
	return string(decodedBytes), name, true
}

func archiveDirectory(absDir, archivePath string) (retErr error) {
	outFile, err := os.Create(archivePath)
	if err != nil {
		return err
	}
	defer func() {
		if retErr != nil {
			_ = outFile.Close()
			_ = os.Remove(archivePath)
		}
	}()

	zw, err := zlib.NewWriterLevel(outFile, zlib.BestCompression)
	if err != nil {
		return err
	}
	tw := tar.NewWriter(zw)

	baseParent := filepath.Dir(absDir)
	walkErr := filepath.WalkDir(absDir, func(currentPath string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := os.Lstat(currentPath)
		if err != nil {
			return err
		}
		var linkTarget string
		if info.Mode()&os.ModeSymlink != 0 {
			linkTarget, err = os.Readlink(currentPath)
			if err != nil {
				return err
			}
		}
		hdr, err := tar.FileInfoHeader(info, linkTarget)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(baseParent, currentPath)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		if info.IsDir() && !strings.HasSuffix(name, "/") {
			name += "/"
		}
		hdr.Name = name
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			inFile, err := os.Open(currentPath)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(tw, inFile)
			closeErr := inFile.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
		}
		return nil
	})
	if walkErr != nil {
		_ = tw.Close()
		_ = zw.Close()
		return walkErr
	}
	if err := tw.Close(); err != nil {
		_ = zw.Close()
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return outFile.Close()
}

func safeExtractTarget(destParent, tarName string) (string, error) {
	if tarName == "" || path.IsAbs(tarName) || strings.HasPrefix(tarName, "\\") || filepath.IsAbs(filepath.FromSlash(tarName)) {
		return "", fmt.Errorf("unsafe archive path: %q", tarName)
	}
	cleaned := path.Clean(tarName)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("unsafe archive path: %q", tarName)
	}
	cleanDest := filepath.Clean(destParent)
	target := filepath.Join(cleanDest, filepath.FromSlash(cleaned))
	rel, err := filepath.Rel(cleanDest, target)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("archive path escapes destination: %q", tarName)
	}
	return target, nil
}

func extractDirArchive(archivePath, destParent string) error {
	inFile, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer inFile.Close()

	zr, err := zlib.NewReader(inFile)
	if err != nil {
		return err
	}
	defer zr.Close()

	tr := tar.NewReader(zr)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		target, err := safeExtractTarget(destParent, hdr.Name)
		if err != nil {
			return err
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, hdr.FileInfo().Mode().Perm()); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			outFile, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, hdr.FileInfo().Mode().Perm())
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(outFile, tr)
			closeErr := outFile.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
		case tar.TypeSymlink:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			_ = os.Remove(target)
			if err := os.Symlink(hdr.Linkname, target); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unsupported archive entry type %q for %q", hdr.Typeflag, hdr.Name)
		}
	}
}
