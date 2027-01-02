// SPDX-License-Identifier: MIT

package config

import "time"

// Defaults of the global flags.
const (
	// DefaultPort is the registered EtherNet/IP port of explicit messaging (TCP and UDP).
	DefaultPort = 44818
	// DefaultTimeout bounds connecting and each request.
	DefaultTimeout = 5 * time.Second
)

// Global holds the flags every command has: the persistent flags of the root command.
type Global struct {
	OutputFormat string        `env:"ETHERNETIPCTL_FORMAT" desc:"Output format: text, json, or table" flag:"format"`
	Timeout      time.Duration `env:"ETHERNETIPCTL_TIMEOUT" desc:"Timeout of connecting and of each request (e.g. 500ms, 5s; 0 = 5s)" flag:"timeout"`
	Port         uint16        `env:"ETHERNETIPCTL_PORT" desc:"Port of the target when the host names none (44818)" flag:"port"`
	Debug        bool          `desc:"Log go-ethernetip's protocol trace to stderr, and show the causes of an error" flag:"debug"`
}

// NewGlobal returns the global flags at their defaults.
func NewGlobal() *Global {
	return &Global{OutputFormat: "text", Timeout: DefaultTimeout, Port: DefaultPort}
}

// RouteConfig routes requests through the target with Unconnected_Send.
type RouteConfig struct {
	Route string `env:"ETHERNETIPCTL_ROUTE" desc:"Route through the target to another device, as port/link pairs, comma-separated: 1/0 is slot 0 of the backplane, 1/0,2/192.168.1.10 then port 2 to that address" flag:"route"`
}

// MessagingConfig selects how explicit requests travel: routed, and unconnected or over a
// Class 3 connection.
type MessagingConfig struct {
	RouteConfig
	Connected bool `env:"ETHERNETIPCTL_CONNECTED" desc:"Send the requests over a connected (Class 3) messaging connection, opened with Forward_Open, instead of as unconnected messages" flag:"connected"`
}

// ReadConfig drives `read`.
type ReadConfig struct {
	MessagingConfig
	All  bool   `desc:"Read every attribute of the instance with Get_Attributes_All (the path is @class/instance)" flag:"all"`
	Type string `env:"ETHERNETIPCTL_TYPE" desc:"Decode the value as this CIP data type: BOOL, SINT, INT, DINT, LINT, USINT, UINT, UDINT, ULINT, REAL, LREAL, BYTE, WORD, DWORD, LWORD, SHORT_STRING, STRING, STRING2 (an array when the data holds several)" flag:"type"`
}

// WriteConfig drives `write`.
type WriteConfig struct {
	MessagingConfig
	Data  string `desc:"Value to write as hex octets, as the target encodes it (0a00, \"0a 00\")" flag:"data"`
	Type  string `desc:"Data type of --value: BOOL, SINT, INT, DINT, LINT, USINT, UINT, UDINT, ULINT, REAL, LREAL, BYTE, WORD, DWORD, LWORD, SHORT_STRING, STRING, STRING2" flag:"type"`
	Value string `desc:"Value to write, with --type; several comma-separated for an array" flag:"value"`
	// ValueGiven tells that --value is on the command line, with an empty text too.
	ValueGiven bool
	Yes        bool `desc:"Confirm the write: without it nothing is sent" flag:"yes"`
}

// ObjectConfig drives `objects` and `object`.
type ObjectConfig struct {
	MessagingConfig
}

// ResetConfig drives `reset`.
type ResetConfig struct {
	RouteConfig
	Type int  `desc:"Reset type of the Identity object: 0 emulates a power cycle, 1 returns to factory defaults" flag:"type"`
	Yes  bool `desc:"Confirm the reset: without it nothing is sent" flag:"yes"`
}

// SessionConfig drives `session`.
type SessionConfig struct {
	RouteConfig
	Connected bool          `env:"ETHERNETIPCTL_CONNECTED" desc:"Also open a connected (Class 3) messaging connection to the Message Router" flag:"connected"`
	Large     bool          `desc:"Open the Class 3 connection with Large_Forward_Open" flag:"large"`
	Size      uint16        `desc:"Connection size of the Class 3 connection in octets (0 = 500, 4000 with --large)" flag:"size"`
	Hold      time.Duration `desc:"Keep the session (and connection) open this long before closing it, e.g. 30s" flag:"hold"`
}

// ConnectionPathConfig names the assemblies of an I/O connection.
type ConnectionPathConfig struct {
	Config uint32 `desc:"Configuration assembly instance (0 = none; sent as instance 0 in the path)" flag:"config"`
	Output uint32 `desc:"O->T connection point: the output assembly (or a heartbeat point for input-only and listen-only connections)" flag:"output"`
	Input  uint32 `desc:"T->O connection point: the input assembly" flag:"input"`
}

// IOConnConfig describes an I/O connection: its path, sizes and intervals.
type IOConnConfig struct {
	ConnectionPathConfig
	OutputSize        uint16        `desc:"Size of the output (O->T) data in octets, without sequence count and run/idle header; 0 for a heartbeat" flag:"output-size"`
	InputSize         uint16        `desc:"Size of the input (T->O) data in octets, without sequence count" flag:"input-size"`
	RPI               time.Duration `desc:"Requested packet interval of both directions, e.g. 10ms" flag:"rpi"`
	Multicast         bool          `desc:"Ask for the input (T->O) data by multicast" flag:"multicast"`
	Large             bool          `desc:"Use Large_Forward_Open (chosen anyway for sizes above 511 octets)" flag:"large"`
	TimeoutMultiplier uint8         `desc:"The connection times out after RPI x 4 << multiplier (0-7)" flag:"timeout-multiplier"`
	ConfigData        string        `desc:"Configuration data sent in the connection path, as hex (an even number of octets); the target writes it to its configuration assembly, so it needs --yes" flag:"config-data"`
	Key               string        `desc:"Electronic key put first in the connection path, as vendor/device-type/product-code/major.minor (decimal or 0x hex; 0 leaves a field unchecked), e.g. 1/12/65001/2.3: a target that is not that device refuses the connection" flag:"key"`
	KeyCompatible     bool          `desc:"Set the compatibility bit of --key: a target with the same major and a minor revision at or above the key's is accepted" flag:"key-compatible"`
}

// TriadConfig is the connection triad that identifies a connection.
type TriadConfig struct {
	ConnectionSerial uint16 `desc:"Connection serial number (0 = random)" flag:"connection-serial"`
	OriginatorVendor uint16 `desc:"Originator vendor ID (0 = 0xFFFF, unregistered)" flag:"originator-vendor"`
	OriginatorSerial uint32 `desc:"Originator serial number (0 = random)" flag:"originator-serial"`
}

// ForwardOpenConfig drives `forward-open`.
type ForwardOpenConfig struct {
	RouteConfig
	IOConnConfig
	TriadConfig
	Keep bool `desc:"Leave the connection open instead of closing it with Forward_Close: the target times it out, or keeps it until forward-close closes it" flag:"keep"`
	Yes  bool `desc:"Confirm that the target writes --config-data to its configuration assembly: without it nothing is sent" flag:"yes"`
}

// ForwardCloseConfig drives `forward-close`.
type ForwardCloseConfig struct {
	RouteConfig
	ConnectionPathConfig
	TriadConfig
	Yes bool `desc:"Confirm that the connection is closed: without it nothing is sent" flag:"yes"`
}

// IOConfig drives `io`.
type IOConfig struct {
	RouteConfig
	IOConnConfig
	IOAddress string `env:"ETHERNETIPCTL_IO_ADDRESS" desc:"Local UDP address of the I/O endpoint; a port other than 2222 is announced to the target in Forward_Open" flag:"io-address"`
	// MulticastInterface is where --multicast joins the group: a name (eth1) or an IPv4
	// address of the interface.
	MulticastInterface string        `desc:"Interface the multicast group is joined on, by name (eth1) or IPv4 address (default: the system's choice); needs --multicast and an --io-address that is not one unicast address" flag:"multicast-interface"`
	Duration           time.Duration `desc:"Stop after this long (0 = until interrupted)" flag:"duration"`
	Count              uint32        `desc:"Stop after this many input samples (0 = until interrupted); a sample is input data with a new sequence count, so that an input which does not change may never reach it" flag:"count"`
	Changes            bool          `desc:"Only write a sample when the input data or run state changes" flag:"changes"`
	OutputData         string        `desc:"Output data to send, as hex (--output-size octets; default zeros); needs --yes" flag:"output-data"`
	Idle               bool          `desc:"Send the output in idle instead of run" flag:"idle"`
	Yes                bool          `desc:"Confirm that the connection writes output data (--output-size above 0) or --config-data: without it nothing is sent" flag:"yes"`
}

// AssemblyConfig drives `assembly read` and `assembly write`.
type AssemblyConfig struct {
	MessagingConfig
	Data string `desc:"Data to write as hex octets (assembly write)" flag:"data"`
	Yes  bool   `desc:"Confirm the write: without it nothing is sent (assembly write)" flag:"yes"`
}

// DiscoverConfig drives `discover`.
type DiscoverConfig struct {
	Address    string        `env:"ETHERNETIPCTL_DISCOVER_ADDRESS" desc:"Where the one ListIdentity request goes: a broadcast address (255.255.255.255, 192.168.1.255) or one device, with an optional :port" flag:"address"`
	Wait       time.Duration `desc:"How long replies are collected" flag:"wait"`
	Local      string        `desc:"Local IPv4 address to send from, which picks the interface" flag:"local"`
	MaxDelay   time.Duration `desc:"Largest delay a device may add to its reply (0 = the device's default)" flag:"max-delay"`
	MaxDevices int           `desc:"Stop after this many replies, at most 65536 (0 = 1024)" flag:"max-devices"`
	// Limit, when positive, is the longest Wait: a --timeout of the command line.
	Limit time.Duration
}

// TagReadConfig drives `tag read` and `tag decode`.
type TagReadConfig struct {
	MessagingConfig
	Count  int  `desc:"Number of elements to read" flag:"count"`
	Decode bool `desc:"Decode a structure value with its templates" flag:"decode"`
}

// TagWriteConfig drives `tag write`.
type TagWriteConfig struct {
	MessagingConfig
	Type  string `desc:"Data type of the value: BOOL, SINT, INT, DINT, LINT, USINT, UINT, UDINT, ULINT, REAL, LREAL, BYTE, WORD, DWORD, LWORD or STRING (Logix STRING)" flag:"type"`
	Value string `desc:"Value to write; several comma-separated for consecutive array elements" flag:"value"`
	// ValueGiven tells that --value is on the command line, with an empty text too.
	ValueGiven bool
	Yes        bool `desc:"Confirm the write: without it nothing is sent" flag:"yes"`
}

// TagWriteManyConfig drives `tag write-many`.
type TagWriteManyConfig struct {
	MessagingConfig
	Yes bool `desc:"Confirm the writes: without it nothing is sent" flag:"yes"`
}

// TagListConfig drives `tag list`.
type TagListConfig struct {
	MessagingConfig
	Program string `desc:"List the tags of this program (Main or Program:Main) instead of the controller-scoped tags" flag:"program"`
	System  bool   `desc:"Include system tags and programs in the list" flag:"system"`
}

// TagWatchConfig drives `tag watch`.
type TagWatchConfig struct {
	MessagingConfig
	Interval time.Duration `desc:"Time between the starts of two rounds, 100ms or more; a round that would begin late is left out and counted" flag:"interval"`
	Count    uint32        `desc:"Stop after this many rounds (0 = until interrupted)" flag:"count"`
	Duration time.Duration `desc:"Begin no round after this long (0 = until interrupted); one that began is finished" flag:"duration"`
	Changes  bool          `desc:"After the first round, only write the tags whose value or outcome is another than in the round before" flag:"changes"`
}

// SnapshotTakeConfig drives `snapshot take`.
type SnapshotTakeConfig struct {
	MessagingConfig
	Project string `desc:"L5X file to note in the snapshot: its fingerprint, and how the declaration of each tag compares with the controller" flag:"project"`
	Output  string `desc:"File to write (required; - = stdout)" flag:"output"`
	Force   bool   `desc:"Replace an existing --output file, or a symbolic link to one; write into a device or a pipe" flag:"force"`
}

// SnapshotCompareConfig drives `snapshot compare`.
type SnapshotCompareConfig struct {
	MessagingConfig
	Controller string `desc:"Take the later snapshot now, of the same tags, from this controller, host[:port], in place of a second file; it is only read" flag:"controller"`
	SchemaOnly bool   `desc:"The exit code is for the types alone, 0 when they are compatible; the report stays the same" flag:"schema-only"`
}

// EDSGenerateConfig drives `eds generate`.
type EDSGenerateConfig struct {
	FromDevice  string   `desc:"Read the identity from this device (host[:port]) instead of the identity flags" flag:"from-device"`
	VendorID    uint16   `desc:"Vendor ID" flag:"vendor-id"`
	VendorName  string   `desc:"Vendor name (default: ODVA's name of --vendor-id)" flag:"vendor-name"`
	DeviceType  uint16   `desc:"Device type (12 = communications adapter)" flag:"device-type"`
	ProductCode uint16   `desc:"Product code" flag:"product-code"`
	Revision    string   `desc:"Major.minor revision" flag:"revision"`
	ProductName string   `desc:"Product name" flag:"product-name"`
	Description string   `desc:"Description of the file (DescText)" flag:"description"`
	Assemblies  []string `desc:"Assembly as instance:size[:name], repeatable (100:32:Input)" flag:"assembly"`
	Connections []string `desc:"I/O connection as config:output:input:output-size:input-size[:rpi[:name]], repeatable (151:150:100:32:32:10ms:Exclusive Owner)" flag:"connection"`
	Date        string   `desc:"Creation date of the file, YYYY-MM-DD or RFC 3339 (default: now)" flag:"date"`
	Output      string   `desc:"File to write (- = stdout)" flag:"output"`
	Force       bool     `desc:"Replace an existing --output file, or a symbolic link to one; write into a device or a pipe" flag:"force"`
}

// EDSCodegenConfig drives `eds codegen`.
type EDSCodegenConfig struct {
	Package string `desc:"Package name of the generated Go file" flag:"package"`
	Output  string `desc:"File to write (- = stdout)" flag:"output"`
	Force   bool   `desc:"Replace an existing --output file, or a symbolic link to one; write into a device or a pipe" flag:"force"`
}

// ProjectValidateConfig drives `project validate`.
type ProjectValidateConfig struct {
	Accept []string `desc:"What the caller answers for, as code or code=name (type-not-described=TIMER; a data type and a tag of that name alike), repeatable or comma-separated: the exit code leaves it out, the report keeps it" flag:"accept"`
}

// ProjectCompareConfig drives `project compare`.
type ProjectCompareConfig struct {
	MessagingConfig
	Controller string   `desc:"Compare with this controller, host[:port], in place of a second file; it is only read" flag:"controller"`
	Accept     []string `desc:"What the caller answers for, as code or code=name (type-not-described=TIMER; a data type and a tag of that name alike), repeatable or comma-separated: the exit code leaves out what is indeterminate for it, the report keeps it" flag:"accept"`
}

// GenerateGoConfig drives `generate go`.
type GenerateGoConfig struct {
	Project string `desc:"L5X file to generate from (required)" flag:"project"`
	// Tags is not split at commas: an element of an array has them in its name.
	Tags    []string `desc:"Tag to generate, or a part of one, repeatable: LineSpeed, Program:Main.Step, Pump.Speed (default all)" flag:"tag" split:"no"`
	Package string   `desc:"Package name of the generated Go file" flag:"package"`
	Output  string   `desc:"File to write (- = stdout)" flag:"output"`
	Force   bool     `desc:"Replace an existing --output file, or a symbolic link to one; write into a device or a pipe" flag:"force"`
}

// AdapterConfig drives `adapter`.
type AdapterConfig struct {
	Config         string   `env:"ETHERNETIPCTL_ADAPTER_CONFIG" desc:"Adapter model file (YAML or JSON); without it the flags describe the adapter" flag:"config"`
	Project        string   `env:"ETHERNETIPCTL_ADAPTER_PROJECT" desc:"Logix project (L5X) to serve as a simulated controller, in place of a model; needs --allow-client or --allow-any-client" flag:"project"`
	Scenario       string   `env:"ETHERNETIPCTL_ADAPTER_SCENARIO" desc:"With --project: file (YAML or JSON) with values to set at given times, and faults" flag:"scenario"`
	Check          bool     `desc:"With --project: read and check everything, report what is served and what is left out, and do not listen" flag:"check"`
	AllowClients   []string `desc:"With --project: IPv4 address or network (CIDR) of a client to let in, repeatable; all others are refused. A filter, not authentication" flag:"allow-client"`
	AllowAnyClient bool     `desc:"With --project: let every client in" flag:"allow-any-client"`

	Listen      string        `env:"ETHERNETIPCTL_LISTEN" desc:"TCP address to listen on, host[:port] (default host 127.0.0.1, loopback only; 0.0.0.0 for every interface; port: --port); ListIdentity is also answered on UDP at the same port" flag:"listen"`
	IOAddress   string        `env:"ETHERNETIPCTL_IO_ADDRESS" desc:"UDP address of implicit (I/O) messaging (default: port 2222 on the listen host)" flag:"io-address"`
	ProductName string        `desc:"Product name of the identity" flag:"product-name"`
	VendorID    uint16        `desc:"Vendor ID of the identity" flag:"vendor-id"`
	ProductCode uint16        `desc:"Product code of the identity" flag:"product-code"`
	Serial      uint32        `desc:"Serial number of the identity" flag:"serial"`
	Revision    string        `desc:"Revision of the identity, major.minor" flag:"revision"`
	Assemblies  []string      `desc:"Assembly as instance:kind[:size], repeatable, kinds input, output, config, input-only, listen-only; without a size it holds no data, as the heartbeat points input-only and listen-only (replaces the default set)" flag:"assembly"`
	Echo        bool          `desc:"Copy the data written to each output assembly to the input assembly of the same size with the lowest instance" flag:"echo"`
	Logix       bool          `desc:"Emulate a Logix tag database with a few demo tags (Rockwell, vendor specific)" flag:"logix"`
	Duration    time.Duration `desc:"Stop after this long (0 = until interrupted)" flag:"duration"`
	Requests    bool          `desc:"Also log every explicit request as an event" flag:"requests"`

	MaxIOTimeout    time.Duration `desc:"Largest timeout (RPI x 4 << multiplier) of an I/O connection, e.g. 10m, at most 512h; one that asks for more is refused (0 = 2m)" flag:"max-io-timeout"`
	MaxIOProduction int           `desc:"Most datagrams a second that are produced for all I/O connections together, a quarter of them for one client host, at most 1000000; a connection beyond that is refused (0 = 40000)" flag:"max-io-production"`
}
