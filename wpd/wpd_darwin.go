//go:build !windows

package wpd

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Mock device directory in workspace
const mockDeviceDir = "mock_device"

type Object struct {
	Id       string
	Name     string
	Size     int64
	ModTime  int64
	IsDir    bool
	ParentId string
}

type Device struct {
	CanCopy bool
	Serial  string
	IsADB   bool
	IsMTP   bool
}

func runCommand(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	var out bytes.Buffer
	cmd.Stdout = &out
	err := cmd.Run()
	return strings.TrimSpace(out.String()), err
}

func killAndroidFileTransfer() {
	_, _ = runCommand("killall", "Android File Transfer")
	_, _ = runCommand("killall", "Android File Transfer Agent")
}

func getADBDevices() []string {
	out, err := runCommand("adb", "devices")
	if err != nil {
		return nil
	}
	lines := strings.Split(out, "\n")
	var serials []string
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "List of devices attached") {
			continue
		}
		parts := strings.Fields(line)
		if len(parts) >= 2 && parts[1] == "device" {
			serials = append(serials, parts[0])
		}
	}
	return serials
}

func checkMtpDeviceConnected() bool {
	out, err := runCommand("mtp-detect")
	if err != nil {
		// If fails due to locked or AFT claimed, let's kill AFT and try again once
		if strings.Contains(out, "libusb_claim_interface() failed") || strings.Contains(out, "Unable to initialize device") {
			fmt.Println("[macOS MTP] 检测到 USB 接口被占用，正在尝试关闭 Android File Transfer 释放连接...")
			killAndroidFileTransfer()
			time.Sleep(1 * time.Second)
			out, err = runCommand("mtp-detect")
			if err != nil {
				return false
			}
		} else {
			return false
		}
	}
	return strings.Contains(out, "Storage Devices:") || strings.Contains(out, "OK.")
}

func translatePath(mtpPath string) string {
	mtpPath = filepath.ToSlash(mtpPath)
	if !strings.HasPrefix(mtpPath, "/") {
		mtpPath = "/" + mtpPath
	}
	if !strings.HasPrefix(mtpPath, "/sdcard") && !strings.HasPrefix(mtpPath, "/storage") {
		return "/sdcard" + mtpPath
	}
	return mtpPath
}

// LIBMTP Helper Parsers
func parseMtpFolders() (map[int]string, map[string]int, error) {
	out, err := runCommand("mtp-folders")
	if err != nil {
		return nil, nil, err
	}

	idToPath := make(map[int]string)
	pathToId := make(map[string]int)

	var activeFolders []string
	lines := strings.Split(out, "\n")
	for _, line := range lines {
		line = strings.TrimRight(line, "\r")
		parts := strings.SplitN(line, "\t", 2)
		if len(parts) != 2 {
			continue
		}

		var id int
		if _, err := fmt.Sscanf(parts[0], "%d", &id); err != nil {
			continue
		}

		rawName := parts[1]
		leadingSpaces := 0
		for _, ch := range rawName {
			if ch == ' ' {
				leadingSpaces++
			} else {
				break
			}
		}

		name := strings.TrimSpace(rawName)
		depth := leadingSpaces / 2

		if depth < len(activeFolders) {
			activeFolders = activeFolders[:depth]
		} else {
			for len(activeFolders) < depth {
				activeFolders = append(activeFolders, "")
			}
		}
		activeFolders = append(activeFolders, name)

		path := "/" + strings.Join(activeFolders, "/")
		idToPath[id] = path
		pathToId[path] = id
	}
	return idToPath, pathToId, nil
}

type MtpFile struct {
	Id       int
	Name     string
	Size     int64
	ParentId int
	Path     string
}

func parseMtpFiles(idToPath map[int]string) ([]MtpFile, error) {
	out, err := runCommand("mtp-files")
	if err != nil {
		return nil, err
	}

	var files []MtpFile
	lines := strings.Split(out, "\n")

	var currentFile MtpFile
	hasFile := false

	for _, line := range lines {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "File ID:") {
			if hasFile {
				if path, ok := idToPath[currentFile.ParentId]; ok {
					currentFile.Path = path + "/" + currentFile.Name
				}
				files = append(files, currentFile)
			}
			currentFile = MtpFile{}
			fmt.Sscanf(line, "File ID: %d", &currentFile.Id)
			hasFile = true
		} else if strings.HasPrefix(line, "Filename:") {
			currentFile.Name = strings.TrimPrefix(line, "Filename:")
			currentFile.Name = strings.TrimSpace(currentFile.Name)
		} else if strings.HasPrefix(line, "File size") {
			parts := strings.Fields(line)
			if len(parts) >= 3 {
				fmt.Sscanf(parts[2], "%d", &currentFile.Size)
			}
		} else if strings.HasPrefix(line, "Parent ID:") {
			fmt.Sscanf(line, "Parent ID: %d", &currentFile.ParentId)
		}
	}
	if hasFile {
		if path, ok := idToPath[currentFile.ParentId]; ok {
			currentFile.Path = path + "/" + currentFile.Name
		}
		files = append(files, currentFile)
	}
	return files, nil
}

type tempFileReadCloser struct {
	*os.File
	tempPath string
}

func (t *tempFileReadCloser) Close() error {
	t.File.Close()
	return os.Remove(t.tempPath)
}

// Package API
func Init() error {
	// Attempt to close standard Android File Transfer to avoid lock
	killAndroidFileTransfer()

	if checkMtpDeviceConnected() {
		fmt.Println("[macOS MTP] 🚀 成功通过原生 MTP (Android File Transfer 协议) 连接到实体安卓设备！")
		return nil
	}

	serials := getADBDevices()
	if len(serials) > 0 {
		fmt.Printf("[macOS MTP] 📱 原生 MTP 未连接。检测到有 %d 个 ADB 设备。启用 ADB 备用引擎！\n", len(serials))
		return nil
	}

	fmt.Println("[macOS MTP] ⚠️ 未检测到任何 MTP 或 ADB 实体设备。启动本地模拟测试目录...")

	// Create mock device directories and a mock backup file so that the user has a ready-to-test setup!
	backupDir := filepath.Join(mockDeviceDir, "iReader", "app")
	targetDir := filepath.Join(mockDeviceDir, "iReader", "app", "com.tencent.weread.eink")

	_ = os.MkdirAll(backupDir, 0755)
	_ = os.MkdirAll(targetDir, 0755)

	// Create a dummy backup file if it doesn't exist
	backupFile := filepath.Join(backupDir, "2.1.1.10245863_900.apk")
	if _, err := os.Stat(backupFile); os.IsNotExist(err) {
		_ = os.WriteFile(backupFile, []byte("MOCK APK BACKUP CONTENT - VERSION 2.1.1"), 0644)
		fmt.Printf("[macOS MTP] 已创建本地模拟备份文件: %s\n", backupFile)
	}
	return nil
}

func Destroy() {
	// No-op
}

func GetDeviceCount() int {
	if checkMtpDeviceConnected() {
		return 1
	}
	serials := getADBDevices()
	if len(serials) > 0 {
		return len(serials)
	}
	if _, err := os.Stat(mockDeviceDir); err == nil {
		return 1
	}
	return 0
}

func ChooseDevice(id int) (*Device, error) {
	if checkMtpDeviceConnected() {
		fmt.Println("[macOS MTP] 🔌 已选择原生 MTP 实体设备。")
		return &Device{CanCopy: false, IsMTP: true, IsADB: false}, nil
	}

	serials := getADBDevices()
	if len(serials) > id {
		s := serials[id]
		fmt.Printf("[macOS MTP] 📱 已选择 Android 实体设备 (ADB 序列号: %s)\n", s)
		return &Device{CanCopy: true, Serial: s, IsADB: true, IsMTP: false}, nil
	}

	fmt.Printf("[macOS MTP] 💻 未找到实体设备，已自动激活本地模拟测试设备 (ID: %d)\n", id)
	return &Device{CanCopy: true, Serial: "MOCK_DEVICE_0", IsADB: false, IsMTP: false}, nil
}

func (d *Device) Release() {
	// No-op
}

func (d *Device) FindObject(path string) *Object {
	if d.IsMTP {
		idToPath, pathToId, err := parseMtpFolders()
		if err != nil {
			return nil
		}

		cleanPath := filepath.ToSlash(path)
		if !strings.HasPrefix(cleanPath, "/") {
			cleanPath = "/" + cleanPath
		}

		// 1. Check if folder
		if folderId, ok := pathToId[cleanPath]; ok {
			return &Object{
				Id:    strconv.Itoa(folderId),
				Name:  filepath.Base(cleanPath),
				IsDir: true,
			}
		}

		// 2. Check if file
		files, err := parseMtpFiles(idToPath)
		if err != nil {
			return nil
		}

		for _, f := range files {
			if f.Path == cleanPath {
				return &Object{
					Id:       strconv.Itoa(f.Id),
					Name:     f.Name,
					Size:     f.Size,
					IsDir:    false,
					ParentId: strconv.Itoa(f.ParentId),
				}
			}
		}
		return nil
	} else if d.IsADB {
		androidPath := translatePath(path)
		cmdStr := fmt.Sprintf("[ -e '%s' ] && echo 'exists' && ([ -d '%s' ] && echo 'dir' || echo 'file')", androidPath, androidPath)
		out, err := runCommand("adb", "-s", d.Serial, "shell", cmdStr)
		if err != nil || !strings.Contains(out, "exists") {
			return nil
		}
		isDir := strings.Contains(out, "dir")

		var size int64
		if !isDir {
			sizeStr, err := runCommand("adb", "-s", d.Serial, "shell", fmt.Sprintf("wc -c < '%s'", androidPath))
			if err == nil {
				fmt.Sscanf(sizeStr, "%d", &size)
			}
		}

		return &Object{
			Id:       androidPath,
			Name:     filepath.Base(androidPath),
			Size:     size,
			IsDir:    isDir,
			ParentId: filepath.Dir(androidPath),
		}
	} else {
		localPath := filepath.Join(mockDeviceDir, filepath.FromSlash(path))
		info, err := os.Stat(localPath)
		if err != nil {
			return nil
		}
		return &Object{
			Id:       localPath,
			Name:     filepath.Base(localPath),
			Size:     info.Size(),
			ModTime:  info.ModTime().Unix(),
			IsDir:    info.IsDir(),
			ParentId: filepath.Dir(localPath),
		}
	}
}

func (d *Device) Delete(id string) error {
	if d.IsMTP {
		fmt.Printf("[macOS MTP] 原生 MTP 正在删除设备文件，ID: %s\n", id)
		_, err := runCommand("mtp-delfile", "-n", id)
		return err
	} else if d.IsADB {
		fmt.Printf("[macOS MTP] ADB 正在删除 Android 设备文件: %s\n", id)
		_, err := runCommand("adb", "-s", d.Serial, "shell", fmt.Sprintf("rm -f '%s'", id))
		return err
	} else {
		fmt.Printf("[Mock MTP] 删除模拟文件: %s\n", id)
		return os.Remove(id)
	}
}

func (d *Device) Copy(parentId string, id string) error {
	if d.IsMTP {
		return fmt.Errorf("MTP does not support on-device copy directly")
	} else if d.IsADB {
		fmt.Printf("[macOS MTP] ADB 正在 Android 设备上将备份文件从 %s 复制到目录 %s...\n", id, parentId)
		_, err := runCommand("adb", "-s", d.Serial, "shell", fmt.Sprintf("cp '%s' '%s/'", id, parentId))
		return err
	} else {
		fmt.Printf("[Mock MTP] 在设备内复制: 从 %s 到目录 %s\n", id, parentId)
		srcFile, err := os.Open(id)
		if err != nil {
			return err
		}
		defer srcFile.Close()

		dstPath := filepath.Join(parentId, filepath.Base(id))
		dstFile, err := os.Create(dstPath)
		if err != nil {
			return err
		}
		defer dstFile.Close()

		_, err = io.Copy(dstFile, srcFile)
		return err
	}
}

func (d *Device) GetReader(id string) (io.ReadCloser, error) {
	if d.IsMTP {
		tmpPath := filepath.Join(os.TempDir(), fmt.Sprintf("mtp_pull_%d_%s", time.Now().UnixNano(), id))
		fmt.Printf("[macOS MTP] 原生 MTP 正在从设备拉取文件至电脑临时目录: %s...\n", tmpPath)
		_, err := runCommand("mtp-getfile", id, tmpPath)
		if err != nil {
			return nil, err
		}

		f, err := os.Open(tmpPath)
		if err != nil {
			os.Remove(tmpPath)
			return nil, err
		}

		return &tempFileReadCloser{File: f, tempPath: tmpPath}, nil
	} else if d.IsADB {
		tmpFile := filepath.Join(os.TempDir(), filepath.Base(id))
		fmt.Printf("[macOS MTP] ADB 正在将文件从 Android 设备拉取到本地临时目录: %s...\n", tmpFile)
		_, err := runCommand("adb", "-s", d.Serial, "pull", id, tmpFile)
		if err != nil {
			return nil, err
		}
		return os.Open(tmpFile)
	} else {
		fmt.Printf("[Mock MTP] 打开读取器: %s\n", id)
		return os.Open(id)
	}
}

func (d *Device) CopyObjectToDevice(parentId string, src io.Reader, obj *Object) (int64, error) {
	if d.IsMTP {
		var localPath string
		var isTemp bool
		var n int64

		if f, ok := src.(*os.File); ok {
			localPath = f.Name()
			if info, err := f.Stat(); err == nil {
				n = info.Size()
			}
		} else {
			tmpPath := filepath.Join(os.TempDir(), fmt.Sprintf("mtp_push_%d_%s", time.Now().UnixNano(), obj.Name))
			f, err := os.Create(tmpPath)
			if err != nil {
				return 0, err
			}
			n, err = io.Copy(f, src)
			f.Close()
			if err != nil {
				os.Remove(tmpPath)
				return n, err
			}
			localPath = tmpPath
			isTemp = true
		}

		fmt.Printf("[macOS MTP] 原生 MTP 正在将文件 %s 推送至设备目录 ID %s...\n", localPath, parentId)
		_, err := runCommand("mtp-connect", "--sendfile", localPath, parentId)
		if isTemp {
			os.Remove(localPath)
		}
		return n, err
	} else if d.IsADB {
		var localPath string
		var isTemp bool
		var n int64

		if f, ok := src.(*os.File); ok {
			localPath = f.Name()
			if info, err := f.Stat(); err == nil {
				n = info.Size()
			}
		} else {
			tmpFile := filepath.Join(os.TempDir(), obj.Name)
			dstFile, err := os.Create(tmpFile)
			if err != nil {
				return 0, err
			}
			n, err = io.Copy(dstFile, src)
			dstFile.Close()
			if err != nil {
				return n, err
			}
			localPath = tmpFile
			isTemp = true
		}

		dstPath := filepath.Join(parentId, obj.Name)
		fmt.Printf("[macOS MTP] ADB 正在将文件推送至 Android 设备: %s...\n", dstPath)
		_, err := runCommand("adb", "-s", d.Serial, "push", localPath, dstPath)
		if isTemp {
			os.Remove(localPath)
		}
		return n, err
	} else {
		dstPath := filepath.Join(parentId, obj.Name)
		fmt.Printf("[Mock MTP] 写入数据到模拟设备: %s\n", dstPath)
		dstFile, err := os.Create(dstPath)
		if err != nil {
			return 0, err
		}
		defer dstFile.Close()
		return io.Copy(dstFile, src)
	}
}

// ListDirectory 列出指定目录下的所有子目录和文件
func ListDirectory(d *Device, path string) ([]*Object, error) {
	if d.IsMTP {
		idToPath, pathToId, err := parseMtpFolders()
		if err != nil {
			return nil, err
		}

		cleanPath := filepath.ToSlash(path)
		if !strings.HasPrefix(cleanPath, "/") {
			cleanPath = "/" + cleanPath
		}

		var targetFolderId int
		if cleanPath != "/" {
			id, ok := pathToId[cleanPath]
			if !ok {
				return nil, fmt.Errorf("directory not found: %s", cleanPath)
			}
			targetFolderId = id
		}

		var list []*Object

		// 1. 查找子文件夹
		for id, fPath := range idToPath {
			if fPath != cleanPath && filepath.Dir(fPath) == cleanPath {
				list = append(list, &Object{
					Id:    strconv.Itoa(id),
					Name:  filepath.Base(fPath),
					IsDir: true,
				})
			}
		}

		// 2. 查找文件
		files, err := parseMtpFiles(idToPath)
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			if f.ParentId == targetFolderId {
				list = append(list, &Object{
					Id:       strconv.Itoa(f.Id),
					Name:     f.Name,
					Size:     f.Size,
					IsDir:    false,
					ParentId: strconv.Itoa(f.ParentId),
				})
			}
		}
		return list, nil

	} else if d.IsADB {
		androidPath := translatePath(path)
		// 使用 adb shell ls -F 列出文件，文件夹名字后面会带 '/'
		out, err := runCommand("adb", "-s", d.Serial, "shell", fmt.Sprintf("ls -F '%s'", androidPath))
		if err != nil {
			return nil, err
		}
		lines := strings.Split(out, "\n")
		var list []*Object
		for _, line := range lines {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			isDir := strings.HasSuffix(line, "/")
			name := strings.TrimSuffix(line, "/")
			list = append(list, &Object{
				Id:    filepath.Join(androidPath, name),
				Name:  name,
				IsDir: isDir,
			})
		}
		return list, nil

	} else {
		// Mock 设备 (本地测试)
		localPath := filepath.Join(mockDeviceDir, filepath.FromSlash(path))
		entries, err := os.ReadDir(localPath)
		if err != nil {
			return nil, err
		}
		var list []*Object
		for _, entry := range entries {
			info, err := entry.Info()
			if err != nil {
				continue
			}
			list = append(list, &Object{
				Id:       filepath.Join(localPath, entry.Name()),
				Name:     entry.Name(),
				Size:     info.Size(),
				IsDir:    entry.IsDir(),
				ParentId: localPath,
			})
		}
		return list, nil
	}
}

